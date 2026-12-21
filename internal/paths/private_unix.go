//go:build unix || js

package paths

import (
	"fmt"
	"os"
	"syscall"
)

// Private makes a folder open to its owner alone, also where an earlier run or another program left it open to others,
// and turns away a path that is a link or belongs to another user.
func Private(dir string) error {
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	// Hand back a folder that fails to show
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	// Keep to a real folder of the user o3s runs as
	if !info.IsDir() || !ok || int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%w: %s", ErrNotPrivate, dir)
	}
	// Leave a folder that is already private as it is
	if info.Mode().Perm() == 0o700 {
		return nil
	}
	return os.Chmod(dir, 0o700) //nolint:gosec // a folder needs its search bit, and only its owner gets it
}
