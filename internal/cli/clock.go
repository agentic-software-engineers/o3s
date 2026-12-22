package cli

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

// newHostClock builds the command that runs inside a home's VM and steps the VM's clock to the wall clock the host
// sends, on a hypervisor that offers the guest no clock of its own.
func newHostClock() *cobra.Command {
	return &cobra.Command{
		Use:   "clock",
		Short: "Step this VM's clock to the wall clock the host sends, until a signal arrives",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return followHere(ctx, cmd.ErrOrStderr())
		},
	}
}
