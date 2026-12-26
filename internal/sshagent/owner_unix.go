//go:build linux || darwin

package sshagent

import (
	"io/fs"
	"net"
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

// peerOwned checks that the process at the other end of the socket runs as the user the process runs as, by the
// credentials the kernel keeps for the connection.
func peerOwned(c net.Conn) error {
	uc, ok := c.(*net.UnixConn)
	// Turn away a connection that is no Unix socket
	if !ok {
		return ErrNotOwned
	}
	raw, err := uc.SyscallConn()
	// Turn away a socket whose descriptor stays out of reach
	if err != nil {
		return ErrNotOwned
	}
	var uid uint32
	var readErr error
	err = raw.Control(func(fd uintptr) { uid, readErr = peerUID(int(fd)) })
	// Turn away a peer of another user, or one whose user stays unknown
	if err != nil || readErr != nil || int(uid) != os.Getuid() {
		return ErrNotOwned
	}
	return nil
}
