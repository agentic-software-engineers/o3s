package cli

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/homes"
)

// newHome builds the commands that show the homes this machine keeps.
func newHome() *cobra.Command {
	c := &cobra.Command{
		Use:   "home",
		Short: "Show the homes this machine keeps, each by its name",
		Args:  usage(cobra.NoArgs),
	}
	c.AddCommand(newHomeLs())
	return c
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
				isolation, folder, state := "process", r.Path, stopped
				// Name a home in its VM by the VM, and read the VM's state where its manager answers
				if r.InVM() {
					isolation, folder, state = "vm", "-", unknown
					// Read the VM's state where its manager answers
					if m, err := managed(r); err == nil {
						// Take the state the manager names
						if s, err := m.state(cmd.Context()); err == nil {
							state = string(s)
						}
					}
				} else if homeStack(cmd.Context(), r).caged() {
					state = running
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Name, isolation, folder, state)
			}
			return w.Flush()
		},
	}
}
