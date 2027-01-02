package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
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

// showAccess writes what the home's host process lets the cage reach, its sign-ins and its secrets, beside the keys
// the cage signs with and the names the firewall refused, as tables or as JSON.
func showAccess(cmd *cobra.Command, asJSON bool) error {
	r, err := cageHome()
	// Hand back a folder that lacks a home
	if err != nil {
		return err
	}
	at := hostd.Locate(r.Name, r.Path)
	a, err := hostd.GetAccess(cmd.Context(), at.Control())
	// Name a process out of reach
	if err != nil {
		return fmt.Errorf("host process out of reach: %w", err)
	}
	now := time.Now()
	a.Keys = accessKeys(cmd.Context(), r.Path)
	names, _ := blocked.Read(at.Blocked(), now)
	a.Blocked = append([]blocked.Name{}, names...)
	// Write the access whole for a script
	if asJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(a)
	}
	return writeAccess(cmd.OutOrStdout(), a, now)
}

// accessKeys lists the keys the home binds with the windows the host process holds open for each, and none for
// settings that fail to read.
func accessKeys(ctx context.Context, dir string) []access.Key {
	c, err := config.Load(dir)
	// List no key for settings that fail to read
	if err != nil {
		return []access.Key{}
	}
	out := []access.Key{}
	// Take every key with its open windows
	for _, k := range homeKeys(ctx, c) {
		key := access.Key{Name: k.Name, Kind: k.Kind, Destinations: k.Destinations, Namespaces: k.Namespaces}
		// Take every window open for the key
		for _, w := range k.Open {
			key.Open = append(key.Open, access.Window{Target: w.Target, Until: w.Until})
		}
		out = append(out, key)
	}
	return out
}

// writeAccess writes every section of the access as a table of its own, each set apart by a blank line and left out
// where it holds no row: the hosts, the sign-ins, the secrets, the keys, the blocked names, what this machine hands
// the cage and the features that widen it.
func writeAccess(out io.Writer, a access.Access, now time.Time) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(menu.ReachHeader, "\t"))
	// Write a row per host the cage reaches
	for _, r := range a.Reach {
		fmt.Fprintln(w, strings.Join(append([]string{r.Host}, menu.Plain(menu.ReachRow(r, now))...), "\t"))
	}
	// Hand back a table that fails to write
	if err := w.Flush(); err != nil {
		return err
	}
	forwards := rows(a.FromMachine, func(f access.Forward) (string, []menu.Cell) { return f.What, menu.ForwardRow(f) })
	// Say so where the engine gives no answer on the cage's mounts
	if a.FromMachine == nil {
		forwards = [][]string{menu.ForwardUnread}
	}
	widens := rows(a.Widen, func(w access.Widening) (string, []menu.Cell) { return w.Feature, menu.WideningRow(w) })
	// Say so where the features of the cage stay unread
	if a.Widen == nil {
		widens = [][]string{menu.WideningUnread}
	}
	tables := []struct {
		header []string
		rows   [][]string
	}{
		{menu.SignInAccessHeader, rows(a.SignIns, func(s access.SignIn) (string, []menu.Cell) { return s.Name, menu.SignInAccessRow(s) })},
		{menu.SecretAccessHeader, rows(a.Secrets, func(s access.Secret) (string, []menu.Cell) { return s.Name, menu.SecretAccessRow(s, now) })},
		{menu.KeyAccessHeader, rows(a.Keys, func(k access.Key) (string, []menu.Cell) { return k.Name, menu.KeyAccessRow(k, now) })},
		{menu.BlockedAccessHeader, rows(a.Blocked, func(n blocked.Name) (string, []menu.Cell) { return n.Name, menu.BlockedRow(n, now) })},
		{menu.ForwardHeader, forwards},
		{menu.WideningHeader, widens},
	}
	// Write every further section as a table of its own
	for _, t := range tables {
		// Hand back a table that fails to write
		if err := writeTable(out, t.header, t.rows); err != nil {
			return err
		}
	}
	return nil
}

// rows reads every item as a row of a table: its name, then its cells in their plain words.
func rows[T any](items []T, row func(T) (string, []menu.Cell)) [][]string {
	out := make([][]string, len(items))
	// Take a row per item
	for i, item := range items {
		name, cells := row(item)
		out[i] = append([]string{name}, menu.Plain(cells)...)
	}
	return out
}

// writeTable writes a table of the rows under the header after a blank line, and nothing where it holds no row.
func writeTable(out io.Writer, header []string, lines [][]string) error {
	// Write nothing where the table holds no row
	if len(lines) == 0 {
		return nil
	}
	fmt.Fprintln(out)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(header, "\t"))
	// Write a row per line
	for _, r := range lines {
		fmt.Fprintln(w, strings.Join(r, "\t"))
	}
	return w.Flush()
}
