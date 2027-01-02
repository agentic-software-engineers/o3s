package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/homeview"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// newHome builds the commands a home's VM runs to take in the files its host keeps.
func newHome() *cobra.Command {
	c := &cobra.Command{
		Use:    "home",
		Short:  "Take in a home's files inside its VM",
		Hidden: true,
		Args:   usage(cobra.NoArgs),
	}
	c.AddCommand(newHomeReceive())
	return c
}

// newHomeReceive builds the command that runs inside a home's VM and takes in the view of the home's files its host
// pushes on stdin, recording the home as one whose files the host owns.
func newHomeReceive() *cobra.Command {
	return &cobra.Command{
		Use:    "receive <name>",
		Short:  "Take in the files of a home its host pushes into this VM, on stdin",
		Hidden: true,
		Args:   usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Turn away a name outside the rules a home's name follows
			if !homes.ValidName(args[0]) {
				return fmt.Errorf("%w: name the home with up to 32 lowercase letters, digits, dashes and underscores, led by a letter or digit", ErrUsage)
			}
			user, err := os.UserHomeDir()
			// Hand back a user's home folder that stays unknown
			if err != nil {
				return err
			}
			r := homes.Record{Name: args[0], Path: filepath.Join(user, paths.FilesFolder), Guest: true}
			// Hand back a view that fails to land
			if err := homeview.Receive(cmd.InOrStdin(), homeview.Place{Home: r.Path, Proxy: paths.Proxy()}); err != nil {
				return err
			}
			// Have the system trust the proxy's CA the view carried, before any tool reaches out through the proxy
			if err := startUnit(cmd.Context(), vm.TrustUnit); err != nil {
				return fmt.Errorf("trust the proxy's CA: %w", err)
			}
			return homes.Save(r)
		},
	}
}

// startUnit starts a unit of the VM's image from inside the VM and waits until it is done, handing back what systemd
// says of one that fails.
func startUnit(ctx context.Context, unit string) error {
	// Name the unit's failure in systemd's words
	if out, err := exec.CommandContext(ctx, "sudo", "-n", "systemctl", "start", unit).CombinedOutput(); err != nil { //nolint:gosec // o3s starts the units of its own image
		return fmt.Errorf("%w\n%s", err, out)
	}
	return nil
}
