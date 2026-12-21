package cli

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"io"
	"log/slog"
	"net"

	"github.com/mdlayher/vsock"

	"github.com/agentic-software-engineers/o3s/internal/capture"
	"github.com/agentic-software-engineers/o3s/internal/fakeip"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// captureHere carries the VM's flows and name lookups to the host's build proxy and DNS over vsock.
func captureHere(ctx context.Context, logs io.Writer) error {
	log := slog.New(slog.NewJSONHandler(logs, nil))
	var epoch [4]byte
	_, _ = rand.Read(epoch[:])
	host := relay.Vsock{CID: vsock.Host}
	to := func(s relay.Service) capture.Dial {
		return func(ctx context.Context) (net.Conn, error) { return host.Dial(ctx, s) }
	}
	return capture.New(capture.Options{
		// Each start most likely takes a window apart from the last, so an address from an earlier start reads as stale
		Store:  fakeip.New(fakeip.Options{Epoch: binary.BigEndian.Uint32(epoch[:]), Log: log}),
		Proxy:  to(relay.BuildProxy),
		DNS:    to(relay.BuildDNS),
		Origin: capture.Original,
		Flow:   capture.FlowSocket,
		Log:    log,
	}).Run(ctx)
}
