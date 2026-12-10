//go:build linux

package relay_test

import (
	"context"
	"net"
	"testing"

	"github.com/mdlayher/vsock"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// newVsockTransport hands a test a vsock transport that reaches this machine itself, and skips the test on a machine
// that lacks vsock.
func newVsockTransport(t *testing.T) dialer {
	t.Helper()
	// Skip on a machine that lacks a vsock device
	if _, err := vsock.ContextID(); err != nil {
		t.Skipf("vsock is out of reach: %v", err)
	}
	return relay.Vsock{CID: vsock.Local}
}

// The vsock transport keeps the transport contract.
func TestVsockTransportHoldsTheContract(t *testing.T) {
	holdsTransportContract(t, newVsockTransport)
}

// A relay inside a VM carries a connection from a service's Unix socket over vsock to the service on the host.
func TestRelayForwardsAUnixSocketOverVsock(t *testing.T) {
	v := newVsockTransport(t)
	host := relay.New(v)
	_ = host.Handle(relay.SSH, answering(fixture.Reply))
	serving(t, host)
	u := relay.Unix{Dir: sockettest.Dir(t)}
	guest := relay.New(u)
	_ = guest.Forward(relay.SSH, func(ctx context.Context) (net.Conn, error) { return v.Dial(ctx, relay.SSH) })
	serving(t, guest)

	got := readAll(t, dialing(t, u, relay.SSH))

	// Require the host's answer to come back through the Unix socket
	if got != fixture.Reply {
		t.Errorf("read through the Unix socket %q, want %q", got, fixture.Reply)
	}
}
