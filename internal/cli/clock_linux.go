package cli

import (
	"context"
	"io"
	"log/slog"

	"github.com/mdlayher/vsock"

	"github.com/agentic-software-engineers/o3s/internal/clock"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// followHere takes the host's wall clock on the VM's clock port and steps the system clock to it past the allowed
// drift.
func followHere(ctx context.Context, logs io.Writer) error {
	l, err := vsock.Listen(vm.GuestClockPort, nil)
	// Hand back a port that fails to listen
	if err != nil {
		return err
	}
	return clock.Serve(ctx, l, clock.Linux{}, slog.New(slog.NewJSONHandler(logs, nil)))
}
