//go:build unix

package sshproxy

import (
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// Hand gives an SSH client the connection itself over the socket it reads the proxy's output from, so the client talks
// to the far side directly and the proxy is free to end.
func Hand(c net.Conn, to *os.File) error {
	sc, ok := c.(syscall.Conn)
	// Turn away a connection that lacks a descriptor of its own
	if !ok {
		return fmt.Errorf("hand over a %T: the connection lacks a descriptor", c)
	}
	raw, err := sc.SyscallConn()
	// Hand back a connection whose descriptor stays out of reach
	if err != nil {
		return err
	}
	var sendErr error
	err = raw.Control(func(fd uintptr) {
		sendErr = unix.Sendmsg(int(to.Fd()), []byte{0}, unix.UnixRights(int(fd)), nil, 0)
	})
	return errors.Join(err, sendErr)
}
