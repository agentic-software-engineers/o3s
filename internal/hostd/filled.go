package hostd

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/fsnotify/fsnotify"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// filled keeps the list of the secrets a home binds for the run that hold a value in the home's folder current with
// the secrets file and the home's allowlist, each beside the marker the home's key derives for it, the list the cage
// reads beside the allowlist as it starts.
type filled struct {
	home, config, secrets, key string
	log                        *slog.Logger
	w                          *fsnotify.Watcher
}

// listFilled writes the home's list from the secrets file and the allowlist as they are now, and watches their folders
// for the changes a later run follows, the watch taking hold before the list is written so no change slips between the
// two. A folder that refuses a watch leaves the list as written, with a log line saying why.
func listFilled(home, secretsFile, key string, log *slog.Logger) *filled {
	f := &filled{home: home, config: filepath.Join(home, config.File), secrets: secretsFile, key: key, log: log}
	w, err := watchFolders(filepath.Dir(f.config), filepath.Dir(f.secrets))
	// Ask for a restart where a folder refuses a watch, the list then following the start alone
	if err != nil {
		log.Error("the list of filled secrets follows no change, restart the host process with o3s host stop and o3s host start",
			"home", home, "file", secretsFile, "err", err)
	}
	f.w = w
	f.write()
	return f
}

// watchFolders watches each folder given, making it for its owner alone where it is yet to exist.
func watchFolders(dirs ...string) (*fsnotify.Watcher, error) {
	w, err := fsnotify.NewWatcher()
	// Hand back a system that refuses a watch
	if err != nil {
		return nil, err
	}
	// Bring every folder under watch
	for _, dir := range dirs {
		// Hand back a folder that fails to appear or to come under watch
		if err := addFolder(w, dir); err != nil {
			_ = w.Close()
			return nil, err
		}
	}
	return w, nil
}

// addFolder makes a folder for its owner alone where it is yet to exist, and brings it under the watch.
func addFolder(w *fsnotify.Watcher, dir string) error {
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return w.Add(dir)
}

// run writes the list again on every change to the secrets file or the allowlist, until the context ends.
func (f *filled) run(ctx context.Context) {
	// Leave the list as written where the files stay out of watch
	if f.w == nil {
		return
	}
	defer f.w.Close()
	watched := []string{filepath.Clean(f.config), filepath.Clean(f.secrets)}
	// Follow the folders' events until the context ends
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-f.w.Events:
			// End with a watch that closed
			if !ok {
				return
			}
			// Write the list again once the secrets file or the allowlist itself changed
			if slices.Contains(watched, filepath.Clean(e.Name)) {
				f.write()
			}
		case err, ok := <-f.w.Errors:
			// End with a watch that closed
			if !ok {
				return
			}
			f.log.Warn("watch the secrets file and the allowlist", "home", f.home, "err", err)
			f.write()
		}
	}
}

// write lists the secrets the allowlist binds for the run that hold a value as the files hold them now, an allowlist
// that fails to read binding none, and logs a list that fails to appear.
func (f *filled) write() {
	store, err := secrets.Load(f.secrets)
	// Log a secrets file that fails to read, leaving the list as it was
	if err != nil {
		f.log.Error("secrets unreadable, leaving the list of filled secrets as it was", "err", err)
		return
	}
	c, err := config.Load(f.home)
	// Log an allowlist that fails to read, which binds no secret while the service refuses every host
	if err != nil {
		f.log.Error("allowlist unreadable, the list of filled secrets is empty until it reads again", "err", err)
	}
	// Log a list that fails to appear
	if err := secrets.WriteFilled(f.home, store, c.BoundSecrets(config.Run), f.key); err != nil {
		f.log.Error("list the filled secrets", "home", f.home, "err", err)
	}
}
