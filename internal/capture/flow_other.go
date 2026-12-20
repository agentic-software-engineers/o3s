//go:build !linux

package capture

import (
	"errors"
	"net"
	"net/netip"
)

// FlowSocket reports that the kernel's transparent proxy carries a UDP flow on Linux alone.
func FlowSocket(netip.AddrPort, netip.AddrPort) (net.Conn, error) {
	return nil, errors.ErrUnsupported
}
