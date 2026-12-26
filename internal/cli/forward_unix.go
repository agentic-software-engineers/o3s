//go:build unix

package cli

import (
	"context"
	"net"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// forward carries each connection on the agent, dns, job and proxy sockets of the cage's folder to the same service on
// the host, one connection to the host for each connection it takes.
func forward(ctx context.Context, cageDir string, dial func(context.Context, relay.Service) (net.Conn, error)) error {
	r := relay.New(relay.Unix{Dir: cageDir})
	// Carry each service to its own on the host
	for _, s := range []relay.Service{relay.Agent, relay.DNS, relay.Job, relay.Proxy} {
		_ = r.Forward(s, func(ctx context.Context) (net.Conn, error) { return dial(ctx, s) })
	}
	return r.Serve(ctx)
}
