//go:build !linux

package capture

import (
	"errors"
	"net"
	"net/netip"
)

// Original reports that the kernel keeps a redirected connection's destination on Linux alone.
func Original(net.Conn) (netip.AddrPort, error) {
	return netip.AddrPort{}, errors.ErrUnsupported
}
