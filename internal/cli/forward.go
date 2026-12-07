package cli

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

// newHostForward builds the command that runs inside a home's VM and carries the connections of its cage and of the
// builds of the cage's image to the host.
func newHostForward() *cobra.Command {
	return &cobra.Command{
		Use:   "forward <cage-folder> <build-folder>",
		Short: "Carry the connections on the sockets in the cage's and the builds' folders to the host, until a signal arrives",
		Args:  usage(cobra.ExactArgs(2)),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return forwardHere(ctx, args[0], args[1])
		},
	}
}
