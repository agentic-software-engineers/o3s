package cli

import (
	"context"
	"io"
	"log/slog"
	"net"

	"github.com/mdlayher/vsock"

	"github.com/agentic-software-engineers/o3s/internal/clock"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// followHere takes the host's wall clock on the VM's clock port and steps the system clock to it past the allowed
// drift.
func followHere(ctx context.Context, logs io.Writer) error {
	l, err := vsock.Listen(vm.GuestClockPort, nil)
	// Hand back a port that fails to listen
	if err != nil {
		return err
	}
	return clock.Serve(ctx, hostOnly{Listener: l}, clock.Linux{}, slog.New(slog.NewJSONHandler(logs, nil)))
}

// hostOnly takes the connections the host opens alone and closes every other, so no process inside the VM sets its
// clock.
type hostOnly struct {
	net.Listener
}

// Accept hands back the next connection the host opened.
func (l hostOnly) Accept() (net.Conn, error) {
	// Take connections until one comes from the host
	for {
		c, err := l.Listener.Accept()
		// Hand back a listener that fails
		if err != nil {
			return nil, err
		}
		// Hand over a connection from the host's context
		if a, ok := c.RemoteAddr().(*vsock.Addr); ok && a.ContextID == vsock.Host {
			return c, nil
		}
		_ = c.Close()
	}
}
