//go:build windows

package relay

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/Microsoft/go-winio"
	"github.com/Microsoft/go-winio/pkg/guid"
)

// ErrNoVM reports a transport whose VM runs nowhere the host can address, as a VM that is stopped.
var ErrNoVM = errors.New("the VM runs nowhere the host can address it")

// VsockHost is a transport over the Hyper-V sockets of one VM, on which the host takes the VM's vsock connections at
// each service's vsock port and reaches the VM's own ports.
type VsockHost struct {
	// VM is the GUID by which Hyper-V sockets address the running VM, empty for a VM that runs nowhere.
	VM guid.GUID
	// Wait is how long a connection into the VM waits for the guest to take it.
	Wait time.Duration
}

// Paths are where the host serves the VM's vsock ports, none for Hyper-V sockets, which the VM's GUID addresses.
func (VsockHost) Paths() []string {
	return nil
}

// Listen waits on the service's vsock port for the VM's connections to the service.
func (v VsockHost) Listen(s Service) (net.Listener, error) {
	port, err := VsockPort(s)
	// Turn away a service outside the relay's set
	if err != nil {
		return nil, err
	}
	// Turn away a VM without an address, which would bind every partition
	if v.VM == (guid.GUID{}) {
		return nil, ErrNoVM
	}
	l, err := winio.ListenHvsock(&winio.HvsockAddr{VMID: v.VM, ServiceID: winio.VsockServiceID(port)})
	// Hand back a port that fails to listen
	if err != nil {
		return nil, err
	}
	return l, nil
}

// Connect opens a connection to a port in the VM, which the guest takes once it serves the port.
func (v VsockHost) Connect(ctx context.Context, port uint32) (net.Conn, error) {
	// Turn away a VM without an address
	if v.VM == (guid.GUID{}) {
		return nil, ErrNoVM
	}
	ctx, cancel := context.WithTimeout(ctx, orDefaultWait(v.Wait))
	defer cancel()
	c, err := winio.Dial(ctx, &winio.HvsockAddr{VMID: v.VM, ServiceID: winio.VsockServiceID(port)})
	// Hand back a port the guest leaves untaken
	if err != nil {
		return nil, err
	}
	return c, nil
}

// orDefaultWait hands back the time a connection waits, the default where it is empty.
func orDefaultWait(wait time.Duration) time.Duration {
	// Fall back to the default time when the time is empty
	if wait <= 0 {
		return defaultWait
	}
	return wait
}
