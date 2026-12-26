//go:build !linux && !darwin

package sshagent

import "net"

// owned turns away every socket, since o3s reads a socket's owner and its peer on Linux and macOS alone.
func owned(string) error {
	return ErrNotOwned
}

// peerOwned turns away every peer, since o3s reads a socket's owner and its peer on Linux and macOS alone.
func peerOwned(net.Conn) error {
	return ErrNotOwned
}
