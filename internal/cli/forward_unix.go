//go:build unix

package cli

import (
	"context"
	"net"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// forward carries each connection on the cage's proxy and dns sockets in the folder to the same service on the host,
// one connection to the host for each connection of the cage.
func forward(ctx context.Context, dir string, dial func(context.Context, relay.Service) (net.Conn, error)) error {
	r := relay.New(relay.Unix{Dir: dir})
	// Carry each of the cage's services to its own on the host
	for _, s := range []relay.Service{relay.Proxy, relay.DNS} {
		_ = r.Forward(s, func(ctx context.Context) (net.Conn, error) { return dial(ctx, s) })
	}
	return r.Serve(ctx)
}
