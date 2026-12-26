//go:build linux || darwin

package sshagent

import (
	"net"
)

// peerUID reads the user of the process at the other end of a Unix socket with the reader given.
func peerUID(c net.Conn, read func(fd int) (uint32, error)) (uint32, error) {
	uc, ok := c.(*net.UnixConn)
	// Turn away a connection that is no Unix socket
	if !ok {
		return 0, ErrNotOwned
	}
	raw, err := uc.SyscallConn()
	// Hand back a socket whose descriptor stays out of reach
	if err != nil {
		return 0, err
	}
	var uid uint32
	var readErr error
	err = raw.Control(func(fd uintptr) { uid, readErr = read(int(fd)) })
	// Hand back a descriptor that fails to reach the reader
	if err != nil {
		return 0, err
	}
	return uid, readErr
}
