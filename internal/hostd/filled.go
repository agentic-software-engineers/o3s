package hostd

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/fsnotify/fsnotify"

	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// filled keeps the list of the secrets that hold a value in a home's folder current with the secrets file, which the
// cage reads beside the allowlist as it starts.
type filled struct {
	home, secrets string
	log           *slog.Logger
	w             *fsnotify.Watcher
}

// listFilled writes the home's list from the secrets file as it is now, and watches the secrets file's folder for the
// changes a later run follows, the watch taking hold before the list is written so no change slips between the two.
// A folder that refuses a watch leaves the list as written, with a log line saying why.
func listFilled(home, secretsFile string, log *slog.Logger) *filled {
	f := &filled{home: home, secrets: secretsFile, log: log}
	w, err := watchFolder(filepath.Dir(secretsFile))
	// Log a secrets folder that refuses a watch, the list then following the start alone
	if err != nil {
		log.Warn("watch the secrets file", "file", secretsFile, "err", err)
	}
	f.w = w
	f.write()
	return f
}

// watchFolder watches a folder, making it for its owner alone where it is yet to exist.
func watchFolder(dir string) (*fsnotify.Watcher, error) {
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	w, err := fsnotify.NewWatcher()
	// Hand back a system that refuses a watch
	if err != nil {
		return nil, err
	}
	// Hand back a folder that fails to come under watch
	if err := w.Add(dir); err != nil {
		_ = w.Close()
		return nil, err
	}
	return w, nil
}

// run writes the list again on every change to the secrets file, until the context ends.
func (f *filled) run(ctx context.Context) {
	// Leave the list as written where the secrets file stays out of watch
	if f.w == nil {
		return
	}
	defer f.w.Close()
	// Follow the folder's events until the context ends
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-f.w.Events:
			// End with a watch that closed
			if !ok {
				return
			}
			// Write the list again once the secrets file itself changed
			if filepath.Clean(e.Name) == filepath.Clean(f.secrets) {
				f.write()
			}
		case err, ok := <-f.w.Errors:
			// End with a watch that closed
			if !ok {
				return
			}
			f.log.Warn("watch the secrets file", "file", f.secrets, "err", err)
			f.write()
		}
	}
}

// write lists the secrets that hold a value as the secrets file holds them now, logging a list that fails to appear.
func (f *filled) write() {
	store, err := secrets.Load(f.secrets)
	// Log a secrets file that fails to read, leaving the list as it was
	if err != nil {
		f.log.Error("secrets unreadable, leaving the list of filled secrets as it was", "err", err)
		return
	}
	// Log a list that fails to appear
	if err := secrets.WriteFilled(f.home, store); err != nil {
		f.log.Error("list the filled secrets", "home", f.home, "err", err)
	}
}
