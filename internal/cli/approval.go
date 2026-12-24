package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// newApproval builds the commands that show the approval queue and answer its entries.
func newApproval() *cobra.Command {
	var asJSON bool
	a := group("approval", "Show, allow or deny what waits for your approval", func(cmd *cobra.Command) error {
		return showApprovals(cmd, asJSON)
	})
	a.Flags().BoolVar(&asJSON, "json", false, "write the queue as JSON")
	a.AddCommand(newApprovalAllow(), newApprovalDeny())
	return a
}

// newApprovalAllow builds the command that grants an entry, a window for the span --for gives.
func newApprovalAllow() *cobra.Command {
	var forValue string
	cmd := &cobra.Command{
		Use:   "allow <id>",
		Short: "Allow what an entry asks, a window for the span --for gives",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			var span time.Duration
			// Read the span the user gives a window
			if forValue != "" {
				d, err := config.ParseFor(forValue)
				// Turn away a span that fails to read
				if err != nil {
					return fmt.Errorf("%w: %w", ErrUsage, err)
				}
				span = d
			}
			return answer(cmd, func(control string) (approval.Entry, error) {
				return hostd.Allow(cmd.Context(), control, args[0], span)
			})
		},
	}
	cmd.Flags().StringVar(&forValue, "for", "", "how long a window stays open, in seconds or as a duration like 90s, 20m, 1h or 1h30m, the span it asked for by default")
	return cmd
}

// newApprovalDeny builds the command that refuses an entry.
func newApprovalDeny() *cobra.Command {
	return &cobra.Command{
		Use:   "deny <id>",
		Short: "Deny what an entry asks",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return answer(cmd, func(control string) (approval.Entry, error) {
				return hostd.Deny(cmd.Context(), control, args[0])
			})
		},
	}
}

// answer sends the user's answer to the home's host process and names the entry as answered.
func answer(cmd *cobra.Command, send func(control string) (approval.Entry, error)) error {
	p, err := hostPlace()
	// Hand back a home whose place fails to settle
	if err != nil {
		return err
	}
	e, err := send(p.Control())
	// Mark a span given to a job as a usage error, and name a process out of reach
	switch {
	case errors.Is(err, approval.ErrJobSpan):
		return fmt.Errorf("%w: %w", ErrUsage, err)
	case errors.Is(err, approval.ErrNoEntry), errors.Is(err, approval.ErrAnswered):
		return err
	case err != nil:
		return fmt.Errorf("host process out of reach: %w", err)
	}
	line := fmt.Sprintf("%s %s, %s", answerVerb(e), e.ID, e.Opens())
	// Name the span an allowed entry holds for
	if e.State == status.Allowed {
		line += " for " + menu.ApprovalSpan(e)
	}
	fmt.Fprintln(cmd.OutOrStdout(), line)
	return nil
}

// answerVerb names how the user answered an entry.
func answerVerb(e approval.Entry) string {
	// Name a refusal as one
	if e.State == status.Denied {
		return "Denied"
	}
	return "Allowed"
}

// showApprovals writes the approval queue of the home's host process, as a table or as JSON.
func showApprovals(cmd *cobra.Command, asJSON bool) error {
	p, err := hostPlace()
	// Hand back a home whose place fails to settle
	if err != nil {
		return err
	}
	entries, err := hostd.Approvals(cmd.Context(), p.Control())
	// Name a process out of reach
	if err != nil {
		return fmt.Errorf("host process out of reach: %w", err)
	}
	// Write the entries whole for a script
	if asJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Approvals []approval.Entry `json:"approvals"`
		}{Approvals: append([]approval.Entry{}, entries...)})
	}
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(menu.ApprovalHeader, "\t"))
	// Write a row per entry
	for _, e := range entries {
		fmt.Fprintln(w, strings.Join(append([]string{e.ID}, menu.Plain(menu.ApprovalRow(e))...), "\t"))
	}
	return w.Flush()
}
