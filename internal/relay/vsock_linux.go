//go:build linux

package relay

import (
	"context"
	"net"

	"github.com/mdlayher/vsock"
)

// Vsock is a transport over vsock, by which code inside a VM reaches the services the host serves on their vsock
// ports.
type Vsock struct {
	// CID is the context a dial reaches and a listener binds to, the host's for a dial from inside a VM.
	CID uint32
}

// Listen waits on the service's vsock port for connections to the service.
func (v Vsock) Listen(s Service) (net.Listener, error) {
	port, err := VsockPort(s)
	// Turn away a service outside the relay's set
	if err != nil {
		return nil, err
	}
	l, err := vsock.ListenContextID(v.CID, port, nil)
	// Hand back a port that fails to listen
	if err != nil {
		return nil, err
	}
	return l, nil
}

// Dial connects to the service's vsock port.
func (v Vsock) Dial(ctx context.Context, s Service) (net.Conn, error) {
	port, err := VsockPort(s)
	// Turn away a service outside the relay's set
	if err != nil {
		return nil, err
	}
	c, err := vsock.DialContext(ctx, v.CID, port, nil)
	// Hand back a service out of reach
	if err != nil {
		return nil, err
	}
	return c, nil
}
