package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// newAccess builds the command that shows what the home's live policy lets the cage do.
func newAccess() *cobra.Command {
	var asJSON bool
	a := group("access", "Show what the cage reaches, as the home's host process enforces it", func(cmd *cobra.Command) error {
		return showAccess(cmd, asJSON)
	})
	a.Flags().BoolVar(&asJSON, "json", false, "write the access as JSON")
	return a
}

// showAccess writes what the home's host process lets the cage reach and its sign-ins, as tables or as JSON.
func showAccess(cmd *cobra.Command, asJSON bool) error {
	control, err := hostControl()
	// Hand back a folder that lacks a home
	if err != nil {
		return err
	}
	a, err := hostd.GetAccess(cmd.Context(), control)
	// Name a process out of reach
	if err != nil {
		return fmt.Errorf("host process out of reach: %w", err)
	}
	// Write the access whole for a script
	if asJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(a)
	}
	now := time.Now()
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(menu.ReachHeader, "\t"))
	// Write a row per host the cage reaches
	for _, r := range a.Reach {
		fmt.Fprintln(w, strings.Join(append([]string{r.Host}, menu.Plain(menu.ReachRow(r, now))...), "\t"))
	}
	// Hand back a table that fails to write
	if err := w.Flush(); err != nil {
		return err
	}
	// Write nothing more where the home holds no sign-in
	if len(a.SignIns) == 0 {
		return nil
	}
	fmt.Fprintln(cmd.OutOrStdout())
	w = tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(menu.SignInAccessHeader, "\t"))
	// Write a row per sign-in
	for _, s := range a.SignIns {
		fmt.Fprintln(w, strings.Join(append([]string{s.Name}, menu.Plain(menu.SignInAccessRow(s))...), "\t"))
	}
	return w.Flush()
}
