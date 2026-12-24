//go:build unix

package sshagent

import (
	"io/fs"
	"os"
	"syscall"
)

// owned checks that the path is a socket the user the process runs as owns, without following a link.
func owned(path string) error {
	info, err := os.Lstat(path)
	// Hand back a path that fails to read
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	// Turn away anything but a socket of this user
	if info.Mode().Type() != fs.ModeSocket || !ok || int(st.Uid) != os.Getuid() {
		return ErrNotOwned
	}
	return nil
}
