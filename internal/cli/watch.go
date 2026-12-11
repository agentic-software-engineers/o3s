package cli

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

// newHostWatch builds the command that runs inside a home's VM and streams each out-of-memory kill there as one JSON
// line, which the host follows over the VM's shell.
func newHostWatch() *cobra.Command {
	return &cobra.Command{
		Use:   "watch",
		Short: "Stream each out-of-memory kill in this system as one JSON line, until a signal arrives or the reader goes",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			var home string
			// Tell the home's cage apart where this system holds a home
			if r, err := currentHome(); err == nil {
				home = r.Path
			}
			return watchHere(ctx, home, cmd.OutOrStdout())
		},
	}
}
