//go:build !linux

package cagebridge

import (
	"errors"
	"net"
)

// OriginalPort reads the port a connection was aimed at, which the packet filter that redirects it records on Linux alone.
func OriginalPort(net.Conn) (int, error) {
	return 0, errors.New("a redirected connection's port is read on Linux")
}
