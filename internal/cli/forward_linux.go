package cli

import (
	"context"

	"github.com/mdlayher/vsock"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// forwardHere carries the cage's connections on the sockets in the folder to the host over vsock.
func forwardHere(ctx context.Context, dir string) error {
	return forward(ctx, dir, relay.Vsock{CID: vsock.Host}.Dial)
}
