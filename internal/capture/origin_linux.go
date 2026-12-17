package capture

import (
	"errors"
	"net"
	"net/netip"

	"golang.org/x/sys/unix"
)

// errNotTCP reports a connection other than TCP, whose destination the kernel keeps for TCP alone.
var errNotTCP = errors.New("the destination is kept for TCP connections alone")

// Original reads where a redirected TCP connection was headed, from the address the kernel's redirect kept.
func Original(c net.Conn) (netip.AddrPort, error) {
	tc, ok := c.(*net.TCPConn)
	// Turn away a connection the kernel keeps no destination for
	if !ok {
		return netip.AddrPort{}, errNotTCP
	}
	raw, err := tc.SyscallConn()
	// Hand back a connection whose socket stays out of reach
	if err != nil {
		return netip.AddrPort{}, err
	}
	var dst netip.AddrPort
	var serr error
	err = raw.Control(func(fd uintptr) {
		// The kernel hands the destination back as a sockaddr_in, which this request's buffer holds
		mreq, err := unix.GetsockoptIPv6Mreq(int(fd), unix.SOL_IP, unix.SO_ORIGINAL_DST)
		// Keep the failure of a socket without a kept destination
		if err != nil {
			serr = err
			return
		}
		a := mreq.Multiaddr
		dst = netip.AddrPortFrom(netip.AddrFrom4([4]byte{a[4], a[5], a[6], a[7]}), uint16(a[2])<<8|uint16(a[3]))
	})
	return dst, errors.Join(err, serr)
}
