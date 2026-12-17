package cli

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

// newHostCapture builds the command that runs inside a home's VM and carries every flow and name lookup of the VM and
// of its containers to the host's build proxy and DNS.
func newHostCapture() *cobra.Command {
	return &cobra.Command{
		Use:   "capture",
		Short: "Carry every flow and name lookup of this VM and its containers to the host, until a signal arrives",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return captureHere(ctx, cmd.ErrOrStderr())
		},
	}
}
