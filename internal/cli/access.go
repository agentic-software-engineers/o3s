package cli

import (
	"encoding/json"
	"fmt"
	"io"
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

// showAccess writes what the home's host process lets the cage reach, its sign-ins, its secrets and the features
// that widen it, as tables or as JSON.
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
	signIns := make([][]string, len(a.SignIns))
	// Take a row per sign-in
	for i, s := range a.SignIns {
		signIns[i] = append([]string{s.Name}, menu.Plain(menu.SignInAccessRow(s))...)
	}
	// Hand back a table of the sign-ins that fails to write
	if err := writeTable(cmd.OutOrStdout(), menu.SignInAccessHeader, signIns); err != nil {
		return err
	}
	secrets := make([][]string, len(a.Secrets))
	// Take a row per secret
	for i, s := range a.Secrets {
		secrets[i] = append([]string{s.Name}, menu.Plain(menu.SecretAccessRow(s, now))...)
	}
	// Hand back a table of the secrets that fails to write
	if err := writeTable(cmd.OutOrStdout(), menu.SecretAccessHeader, secrets); err != nil {
		return err
	}
	var widens [][]string
	// Take a row per feature that widens the cage
	for _, row := range menu.WideningRows(a.Widen) {
		widens = append(widens, menu.Plain(row))
	}
	return writeTable(cmd.OutOrStdout(), menu.WideningHeader, widens)
}

// writeTable writes a table of the rows under the header after a blank line, and nothing where it holds no row.
func writeTable(out io.Writer, header []string, rows [][]string) error {
	// Write nothing where the table holds no row
	if len(rows) == 0 {
		return nil
	}
	fmt.Fprintln(out)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(header, "\t"))
	// Write a row per line
	for _, r := range rows {
		fmt.Fprintln(w, strings.Join(r, "\t"))
	}
	return w.Flush()
}
