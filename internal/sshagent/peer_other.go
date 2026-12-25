//go:build !linux && !darwin

package sshagent

import "net"

// peerOwned turns away every peer, since o3s reads a socket's peer on Linux and macOS alone.
func peerOwned(net.Conn) error {
	return ErrNotOwned
}
