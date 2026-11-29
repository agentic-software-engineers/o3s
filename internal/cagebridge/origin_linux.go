package cagebridge

import (
	"errors"
	"net"

	"golang.org/x/sys/unix"
)

// OriginalPort reads the port a connection was aimed at before the packet filter redirected it to the listener.
func OriginalPort(c net.Conn) (int, error) {
	tc, ok := c.(*net.TCPConn)
	// Turn away a connection other than TCP
	if !ok {
		return 0, errors.New("a redirected connection is TCP")
	}
	raw, err := tc.SyscallConn()
	// Hand back a socket that fails to open to the kernel
	if err != nil {
		return 0, err
	}
	var port int
	var serr error
	err = raw.Control(func(fd uintptr) {
		// The kernel hands the original destination back as an IPv4 socket address in the space of an IPv6 request
		mreq, err := unix.GetsockoptIPv6Mreq(int(fd), unix.SOL_IP, unix.SO_ORIGINAL_DST)
		// Keep the error of a destination the kernel leaves unnamed
		if err != nil {
			serr = err
			return
		}
		port = int(mreq.Multiaddr[2])<<8 | int(mreq.Multiaddr[3])
	})
	return port, errors.Join(err, serr)
}
