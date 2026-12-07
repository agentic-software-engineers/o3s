//go:build unix

package cli

import (
	"context"
	"net"

	"golang.org/x/sync/errgroup"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// forward carries each connection on the proxy and dns sockets of the cage's folder and of the builds' folder to the
// same service on the host, one connection to the host for each connection it takes.
func forward(ctx context.Context, cageDir, buildDir string, dial func(context.Context, relay.Service) (net.Conn, error)) error {
	g, ctx := errgroup.WithContext(ctx)
	// Carry the cage's services and the builds' services, each from a folder of its own
	for dir, services := range map[string][]relay.Service{buildDir: {relay.BuildDNS, relay.BuildProxy}, cageDir: {relay.DNS, relay.Proxy}} {
		r := relay.New(relay.Unix{Dir: dir})
		// Carry each service to its own on the host
		for _, s := range services {
			_ = r.Forward(s, func(ctx context.Context) (net.Conn, error) { return dial(ctx, s) })
		}
		g.Go(func() error { return r.Serve(ctx) })
	}
	return g.Wait()
}
