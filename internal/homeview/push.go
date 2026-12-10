package homeview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// Push streams the view of a home's files through the VM's shell into the command that receives it there, and names
// the command's own words where it fails.
func Push(ctx context.Context, s vm.Shell, name string, receive []string, home, cert string) error {
	pr, pw := io.Pipe()
	written := make(chan error, 1)
	go func() {
		err := Write(pw, home, cert)
		pw.CloseWithError(err)
		written <- err
	}()
	var errOut bytes.Buffer
	err := s.Exec(ctx, name, pr, io.Discard, &errOut, receive...)
	_ = pr.CloseWithError(io.ErrClosedPipe)
	wrote := <-written
	// Leave out the closed pipe of a command that ended before the view did, whose own failure tells why
	if errors.Is(wrote, io.ErrClosedPipe) {
		wrote = nil
	}
	// Name a receiving command that fails, in its own words
	if err != nil {
		return errors.Join(wrote, fmt.Errorf("push the home's files into the VM %s: %w: %s", name, err, bytes.TrimSpace(errOut.Bytes())))
	}
	return wrote
}

// Watch watches every folder of a home, since fsnotify watches the entries of a folder and leaves its subfolders to
// watches of their own, as Kata's shim watches the folders whose files it copies into its VM.
type Watch struct {
	home string
	w    *fsnotify.Watcher
}

// NewWatch starts watching every folder of a home.
func NewWatch(home string) (*Watch, error) {
	w, err := fsnotify.NewWatcher()
	// Hand back a system that refuses a watch
	if err != nil {
		return nil, err
	}
	// Hand back a home whose folders fail to come under watch
	if err := watchFolders(w, home); err != nil {
		return nil, errors.Join(err, w.Close())
	}
	return &Watch{home: home, w: w}, nil
}

// watchFolders watches a folder and every folder below it, passing over links. Adding a folder under watch already
// keeps its watch, so a walk over the whole home takes in the folders that appeared or moved since the last one.
func watchFolders(w *fsnotify.Watcher, dir string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		// Watch every folder, and hand back one that fails to read
		if err != nil || !d.IsDir() {
			return err
		}
		return w.Add(path)
	})
}

// Run pushes the view as the watch starts, as Kata's shim copies a watched folder into its VM when it shares it, and
// again once the home's files have changed and the changes have settled for the given while, until the context ends.
// Before each push it walks the home and takes every folder that appeared or moved under watch, since a renamed folder
// loses its watch, and the same walk follows a watch that lost events. A push that fails waits for the next change, and
// the log names it.
func (w *Watch) Run(ctx context.Context, settle time.Duration, push func(context.Context) error, log *slog.Logger) error {
	defer w.w.Close()
	// Discard the log lines while the caller leaves the log empty
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	timer := time.NewTimer(0)
	// Push once now, and again once changes settle, until the context ends
	for {
		select {
		case <-ctx.Done():
			return nil
		case _, ok := <-w.w.Events:
			// End where the watch has closed
			if !ok {
				return nil
			}
			timer.Reset(settle)
		case err, ok := <-w.w.Errors:
			// End where the watch has closed
			if !ok {
				return nil
			}
			log.Warn("watch the home's files", "home", w.home, "err", err)
			timer.Reset(settle)
		case <-timer.C:
			// Log a folder that fails to come under watch, which the next walk tries again
			if err := watchFolders(w.w, w.home); err != nil {
				log.Warn("watch the home's folders", "home", w.home, "err", err)
			}
			// Log a push that fails, which the next change makes again
			if err := push(ctx); err != nil {
				log.Warn("push the home's files", "home", w.home, "err", err)
			}
		}
	}
}
