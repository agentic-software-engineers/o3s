package cli

import (
	"context"

	"github.com/mdlayher/vsock"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// forwardHere carries the connections on the sockets in the cage's folder to the host over vsock.
func forwardHere(ctx context.Context, cageDir string) error {
	return forward(ctx, cageDir, relay.Vsock{CID: vsock.Host}.Dial)
}
