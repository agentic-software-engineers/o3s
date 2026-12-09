package vm

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// cloneFile makes a new file that shares every block of the source, and leaves none behind where the filesystem keeps
// each file's blocks apart.
func cloneFile(src, dst string) error {
	in, err := os.Open(src)
	// Hand back a source out of reach
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	// Hand back a file that fails to appear
	if err != nil {
		return err
	}
	err = errors.Join(unix.IoctlFileClone(int(out.Fd()), int(in.Fd())), out.Close())
	// Remove a file the filesystem leaves unshared
	if err != nil {
		_ = os.Remove(dst)
	}
	return err
}
