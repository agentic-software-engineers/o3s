package cli

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// newVZRun builds the command that runs a home's VM in Apple's Virtualization framework, in a process of its own that
// the VM's driver starts.
func newVZRun() *cobra.Command {
	return &cobra.Command{
		Use:    "vz-run <vm-folder>",
		Short:  "Run the VM in a folder until it powers off, asking it to power off once a signal arrives",
		Hidden: true,
		Args:   usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return vm.RunVZ(ctx, args[0], cmd.ErrOrStderr())
		},
	}
}
