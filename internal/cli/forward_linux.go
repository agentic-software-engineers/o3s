package cli

import (
	"context"

	"github.com/mdlayher/vsock"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// forwardHere carries the connections on the sockets in the folder to the host over vsock, along the routes given.
func forwardHere(ctx context.Context, dir string, routes map[relay.Service]relay.Service) error {
	return forward(ctx, dir, routes, relay.Vsock{CID: vsock.Host}.Dial)
}
