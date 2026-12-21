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
// watches of their own.
type Watch struct {
	home string
	w    *fsnotify.Watcher
	// asks carries the pushes asked for, each waiting for how it went.
	asks chan chan error
	// ended closes once Run has ended, so a push asked for after it learns so.
	ended chan struct{}
}

// ErrWatchEnded reports a push asked for once the watch has ended.
var ErrWatchEnded = errors.New("the watch of the home's files has ended")

// Timing is how a watch paces its pushes.
type Timing struct {
	// Settle is how long the home's files stay unchanged before a push, so a burst of writes makes one push.
	Settle time.Duration
	// Retry is how long a failed push waits before the watch tries it again, the wait doubling with each failure up
	// to MaxRetry.
	Retry, MaxRetry time.Duration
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
	return &Watch{home: home, w: w, asks: make(chan chan error), ended: make(chan struct{})}, nil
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

// Push asks the running watch to push the view at once, and hands back how the push went.
func (w *Watch) Push(ctx context.Context) error {
	done := make(chan error, 1)
	// Hand the ask to the watch, or stop where the watch has ended or the context ends
	select {
	case w.asks <- done:
	case <-w.ended:
		return ErrWatchEnded
	case <-ctx.Done():
		return ctx.Err()
	}
	// Wait for the push's outcome, or stop where the context ends
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Run pushes the view as the watch starts, again once the home's files have changed and the changes have settled,
// and at once when asked, until the context ends. Before each push it walks the home and takes every folder that
// appeared or moved under watch, since a renamed folder loses its watch, and the same walk follows a watch that lost
// events. A push that fails is tried again after a wait that grows with each failure, so a VM that was down gets the
// files once it is up, and the log names each failure.
func (w *Watch) Run(ctx context.Context, t Timing, push func(context.Context) error, log *slog.Logger) error {
	defer close(w.ended)
	defer w.w.Close()
	// Discard the log lines while the caller leaves the log empty
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	retry := t.Retry
	attempt := func() error {
		// Log a folder that fails to come under watch, which the next walk tries again
		if err := watchFolders(w.w, w.home); err != nil {
			log.Warn("watch the home's folders", "home", w.home, "err", err)
		}
		err := push(ctx)
		// Count a push that lands as the end of the failures
		if err == nil {
			retry = t.Retry
		}
		return err
	}
	timer := time.NewTimer(0)
	// again waits for the next push where one landed, and tries a failed one again once its wait is over
	again := func(err error) {
		// Wait for the next change or ask after a push that lands
		if err == nil {
			timer.Stop()
			return
		}
		log.Warn("push the home's files", "home", w.home, "err", err, "retry", retry)
		timer.Reset(retry)
		retry = min(2*retry, t.MaxRetry)
	}
	// Push once now, again once changes settle or a failed push waits its turn, and when asked, until the context ends
	for {
		// Take whichever comes first, the context's end, a change, a watch error, an ask or the timer
		select {
		case <-ctx.Done():
			return nil
		case _, ok := <-w.w.Events:
			// End where the watch has closed
			if !ok {
				return nil
			}
			timer.Reset(t.Settle)
		case err, ok := <-w.w.Errors:
			// End where the watch has closed
			if !ok {
				return nil
			}
			log.Warn("watch the home's files", "home", w.home, "err", err)
			timer.Reset(t.Settle)
		case done := <-w.asks:
			err := attempt()
			done <- err
			again(err)
		case <-timer.C:
			again(attempt())
		}
	}
}
