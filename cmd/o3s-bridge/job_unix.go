//go:build unix

package main

import (
	"context"
	"net"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// dialJob opens a call to the host's job service on its socket in the folder.
func dialJob(ctx context.Context, sockets string) (net.Conn, error) {
	return relay.Unix{Dir: sockets}.Dial(ctx, relay.Job)
}
