package cli

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/homes"
)

// newList builds the command that lists every home this machine keeps, with where it runs and where it stands.
func newList() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List every home with its isolation, its folder and its state",
		Args:    usage(cobra.NoArgs),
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
							state = s.Word()
						}
					}
				} else if homeStack(cmd.Context(), r).caged() {
					state = running
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.Name, isolation, r.Path, state)
			}
			return shown(cmd, w.Flush())
		},
	}
}
