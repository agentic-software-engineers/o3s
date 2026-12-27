//go:build unix

package cli

import (
	"context"
	"net"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// forward carries each connection on the sockets of the folder to the service on the host its route names, one
// connection to the host for each connection it takes.
func forward(ctx context.Context, dir string, routes map[relay.Service]relay.Service, dial func(context.Context, relay.Service) (net.Conn, error)) error {
	r := relay.New(relay.Unix{Dir: dir})
	// Carry each socket to its service on the host
	for socket, service := range routes {
		_ = r.Forward(socket, func(ctx context.Context) (net.Conn, error) { return dial(ctx, service) })
	}
	return r.Serve(ctx)
}
