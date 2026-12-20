package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/homeview"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// newHome builds the commands that show the homes this machine keeps.
func newHome() *cobra.Command {
	c := &cobra.Command{
		Use:   "home",
		Short: "Show the homes this machine keeps, each by its name",
		Args:  usage(cobra.NoArgs),
	}
	c.AddCommand(newHomeLs(), newHomeReceive())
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
			if out, err := exec.CommandContext(cmd.Context(), "sudo", "-n", "systemctl", "start", vm.TrustUnit).CombinedOutput(); err != nil {
				return fmt.Errorf("trust the proxy's CA: %w\n%s", err, out)
			}
			return homes.Save(r)
		},
	}
}

// newHomeLs builds the command that lists every home this machine keeps, with where it runs and where it stands.
func newHomeLs() *cobra.Command {
	return &cobra.Command{
		Use:   "ls",
		Short: "List every home with its isolation, its folder and its state",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tISOLATION\tFOLDER\tSTATE")
			// Write every home on a line of its own
			for _, r := range homes.List() {
				isolation, state := "process", stopped
				// Name a home in its VM by the VM, and read the VM's state where its driver answers
				if r.Driven() {
					isolation, state = "vm", unknown
					// Read the VM's state where its driver answers
					if m, err := managed(r); err == nil {
						// Take the state the driver names
						if s, err := m.state(cmd.Context()); err == nil {
							state = string(s)
						}
					}
				} else if homeStack(cmd.Context(), r).caged() {
					state = running
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Name, isolation, r.Path, state)
			}
			return w.Flush()
		},
	}
}
