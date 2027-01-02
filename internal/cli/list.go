package cli

import (
	"context"
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// newList builds the command that lists every home this machine keeps, with where it runs, where it stands, and whether
// its VM's next start boots a new image.
func newList() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List every home with its isolation, its folder, its state and its VM's image",
		Args:    usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tISOLATION\tFOLDER\tSTATE\tIMAGE")
			// Write every home on a line of its own
			for _, r := range homes.List() {
				isolation, state, image := "process", stopped, "-"
				// Name a home in its VM by the VM, and read the VM's state and image where its driver answers
				if r.Driven() {
					isolation, state, image = "vm", unknown, string(unknown)
					// Read the VM's state and image where its driver answers
					if m, err := managed(r); err == nil {
						// Take the state the driver names
						if s, err := m.state(cmd.Context()); err == nil {
							state = s.Word()
						}
						image = m.image(cmd.Context())
					}
				} else if homeStack(cmd.Context(), r).caged() {
					state = running
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", r.Name, isolation, r.Path, state, image)
			}
			return w.Flush()
		},
	}
}

// image names the image the machine's VM boots at its next start: its current one, or a new one by the day it was
// staged, urgent where it brings an urgent fix.
func (m machine) image(ctx context.Context) string {
	w, err := m.d.Waiting(ctx, m.name)
	// Name an image the driver leaves unknown, or a VM yet to be made, as unknown
	if err != nil {
		return string(unknown)
	}
	// Name a VM that boots the image it has
	if w.Since.IsZero() {
		return "current"
	}
	// Name an urgent fix that waits
	if w.Urgent != "" {
		return string(status.Urgent) + since(w)
	}
	return "new" + since(w)
}

// since names the day on the user's calendar the image that waits for a VM's next start was staged.
func since(w vm.Waiting) string {
	return " since " + w.Since.Local().Format(time.DateOnly)
}
