package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// newFirewall builds the commands that show, allow and remove hosts.
func newFirewall() *cobra.Command {
	var asJSON bool
	fw := group("firewall", "Show, allow or remove the hosts the cage may reach, and the names it was refused", func(cmd *cobra.Command) error {
		return showFirewall(cmd, asJSON)
	})
	fw.Flags().BoolVar(&asJSON, "json", false, "write the allowed hosts and the blocked names as JSON")
	fw.AddCommand(edits(newFirewallAdd()), edits(newFirewallRm()), edits(newFirewallPrune()))
	return fw
}

// newFirewallAdd builds the command that allows hosts, or updates the ones it names.
func newFirewallAdd() *cobra.Command {
	var ch config.Change
	var b config.Binding
	var build bool
	var forValue string
	var yes bool
	cmd := &cobra.Command{
		Use:   "add <host>...",
		Short: "Allow hosts, or update them",
		Args:  usage(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			now := time.Now()
			// Open the hosts for the builds where the command asks
			if build {
				ch.Phase = config.Build
			}
			// Open a rule to every request where the command names any for it, which stands alone
			for _, r := range []struct {
				flag string
				list *[]string
				open *bool
			}{{"--method", &b.Methods, &ch.AnyMethod}, {"--path", &b.Paths, &ch.AnyPath}} {
				// Read any as the rule left open
				if slices.ContainsFunc(*r.list, func(v string) bool { return strings.EqualFold(v, config.AnyRule) }) {
					// Turn away any beside other entries
					if len(*r.list) > 1 {
						return fmt.Errorf("%s %s stands alone", r.flag, config.AnyRule)
					}
					*r.list, *r.open = nil, true
				}
			}
			ruled := b.Name != "" || b.Username != "" || ch.AnyMethod || ch.AnyPath || len(b.Inject)+len(b.Methods)+len(b.Paths)+len(b.Helper) > 0
			// Take the hosts' secrets off where the command passes "none" as the secret, or bind the one it names
			switch {
			case b.Name == config.WithoutSecret:
				ch.NoSecret = true
			case ruled:
				ch.Secrets = []config.Binding{b}
			}
			var end string
			// Read the end the duration reaches, or for good
			if forValue != "" && forValue != config.OpenForGood {
				d, err := parseFor(forValue)
				// Hand back a duration that reads as zero time
				if err != nil {
					return err
				}
				end = config.EndTime(now.Add(d))
			}
			// End the secret where the command binds one, and the hosts otherwise, for good meaning with the host
			switch {
			case ruled && b.Name != config.WithoutSecret && forValue == config.OpenForGood:
				ch.SecretsWithHost = true
			case ruled && b.Name != config.WithoutSecret:
				ch.Secrets[0].Expires = end
			case forValue == config.OpenForGood:
				ch.ForGood = true
			default:
				ch.Expires = end
			}
			c, err := homeConfig()
			// Hand back a home that fails to load
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			sooner, ports := false, false
			// Name everyone each host reaches that would close sooner than it does now, and each port a host closes
			for _, name := range args {
				h, ok := c.Find(name)
				one := ch
				one.Name = name
				// Turn away a change the allowlist turns away before asking about it, on settings the command reads again
				if _, err := c.Allow(one); err != nil {
					return err
				}
				// Leave a host the allowlist lacks to join
				if !ok {
					continue
				}
				// Name the consequences for a host the change closes sooner
				if narrows(h.Expires, ch.Expires) {
					consequences(out, h, forValue, ch.Expires, now)
					sooner = true
				}
				// Name the ports a host closes that the change leaves out
				if closed := h.Closes(ch.Ports); len(closed) > 0 {
					fmt.Fprintf(out, "%s allows %s.\n", h.Name, portsWord(h.Ports))
					fmt.Fprintf(out, "With --port %s it closes %s.\n", config.JoinPorts(slices.Compact(slices.Sorted(slices.Values(ch.Ports)))), portsWord(closed))
					ports = true
				}
			}
			// Ask before any host closes sooner than it would, or closes a port
			if sooner || ports {
				action := "close sooner"
				// Name the ports the answer closes, beside the sooner end where both come
				switch {
				case sooner && ports:
					action = "close sooner and close ports"
				case ports:
					action = "close ports"
				}
				ok, err := confirm(cmd.InOrStdin(), out, isTerminal(cmd.InOrStdin()), yes, action)
				// Hand back an answer that fails to arrive
				if err != nil {
					return err
				}
				// Leave the allowlist as it was when the user declines
				if !ok {
					fmt.Fprintln(out, "Left the allowlist as it was")
					return nil
				}
			}
			return change(cmd, config.Load, func(c *config.Config) error {
				// Allow every host the command names as one change that lands whole
				for _, name := range args {
					one := ch
					one.Name = name
					diffs, err := c.Allow(one)
					// Hand back a change the allowlist turns away
					if err != nil {
						return err
					}
					// List the fields an update changed, under the host they belong to
					if len(diffs) > 0 {
						fmt.Fprintln(out, name)
						// Show every changed field with its value before and after
						for _, d := range diffs {
							// Show end times as the local clock time they close at
							if d.Field == "expires" || strings.HasSuffix(d.Field, ".expires") {
								d.Old, d.New = config.ClosesAtOrNone(d.Old, now), config.ClosesAt(d.New, now)
							}
							empty := "none"
							// Name a methods or paths rule left open as any
							if strings.HasSuffix(d.Field, ".methods") || strings.HasSuffix(d.Field, ".paths") {
								empty = config.AnyRule
							}
							say(out, fmt.Sprintf("  ~ %s %s -> %s", d.Field, words.Or(d.Old, empty), words.Or(d.New, empty)))
						}
					}
					h, _ := c.Find(name)
					fmt.Fprintln(out, allowed(h, now))
					closed := config.ClosedUnder(h.Name)
					// Name the networks the range leaves closed, and what opens them
					if len(closed) > 0 {
						verb := "stays"
						// Speak of several networks in the plural
						if len(closed) > 1 {
							verb = "stay"
						}
						fmt.Fprintf(out, "%s %s closed, as a private or special-use network opens to an entry inside it alone\n", words.JoinAnd(closed), verb)
					}
				}
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&build, "build", false, "allow the hosts for the builds that make the cage's image, in place of the cage")
	cmd.Flags().StringVar(&forValue, "for", "", "keep the hosts open this long, as seconds or a duration like 20m or 1h, or good to open them for good (default for good); with --secret, how long the secret stays bound, good ending it with the host")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "close a host sooner or close its ports without asking")
	cmd.Flags().IntSliceVarP(&ch.Ports, "port", "p", nil, "a port the hosts allow, 1-65535, repeatable, the ports given in place of the ones a host has, asking before one closes (default 443)")
	cmd.Flags().StringVar(&b.Name, "secret", "", "the name of the secret the proxy injects for these hosts, or none to take it off")
	cmd.Flags().StringSliceVar(&b.Inject, "inject", nil, "where the secret goes: header, header:<name>, query or body, repeatable, or cert alone (default header)")
	cmd.Flags().StringSliceVar(&b.Methods, "method", nil, "an HTTP method the secret may go with, repeatable, or any to allow every method again (default every method)")
	cmd.Flags().StringArrayVar(&b.Paths, "path", nil, "a path glob the secret may go to, * within a segment and ** across segments, repeatable, or any to allow every path again (default every path)")
	cmd.Flags().StringVar(&b.Username, "username", "", "the name the helpers answer beside the secret's marker (default "+config.DefaultUsername+")")
	cmd.Flags().StringSliceVar(&b.Helper, "helper", nil, "a credential helper that hands out the secret's marker: "+strings.Join(config.Helpers, ", ")+", repeatable")
	return cmd
}

// newFirewallRm builds the command that takes hosts the user or o3s needs off the allowlist, once the user agrees.
func newFirewallRm() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <host>...",
		Short: "Remove hosts",
		Args:  usage(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := workingHome()
			// Hand back a working folder that stays unknown
			if err != nil {
				return err
			}
			c, err := config.LoadToRemove(dir)
			// Hand back a home that fails to load
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			dry := c
			dry.Hosts = slices.Clone(c.Hosts)
			// Name what removing each host does under its entry's name, before anything changes
			for _, name := range args {
				h, _ := dry.Find(name)
				kept, err := dry.Remove(name)
				// Hand back a removal the allowlist turns away
				if err != nil {
					return err
				}
				// Name a host that stays for what still needs it
				if len(kept) > 0 {
					say(out, fmt.Sprintf("  ~ %s stays open, still needed by %s", h.Name, words.JoinAnd(kept)))
					continue
				}
				say(out, fmt.Sprintf("  - %s:%s", h.Name, config.JoinPorts(h.Ports)))
			}
			ok, err := confirm(cmd.InOrStdin(), out, isTerminal(cmd.InOrStdin()), yes, "remove")
			// Hand back an answer that fails to arrive
			if err != nil {
				return err
			}
			// Leave the allowlist as it was when the user declines
			if !ok {
				fmt.Fprintln(out, "Left the allowlist as it was")
				return nil
			}
			return change(cmd, config.LoadToRemove, func(c *config.Config) error {
				// Remove every host the command names, naming each by its entry
				for _, name := range args {
					h, _ := c.Find(name)
					kept, err := c.Remove(name)
					// Hand back a removal the allowlist turns away
					if err != nil {
						return err
					}
					// Name what still needs a host that stays
					if len(kept) > 0 {
						fmt.Fprintf(out, "Kept %s, still needed by %s\n", h.Name, words.JoinAnd(kept))
						continue
					}
					fmt.Fprintf(out, "Removed %s\n", h.Name)
				}
				return nil
			})
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "remove without asking")
	return cmd
}

// showFirewall writes the allowed hosts and the names the firewall refused, as tables or as JSON.
func showFirewall(cmd *cobra.Command, asJSON bool) error {
	c, err := homeConfig()
	// Hand back a home that fails to load
	if err != nil {
		return err
	}
	_, store, err := loadSecrets()
	// Hand back a secrets file that fails to load
	if err != nil {
		return err
	}
	now := time.Now()
	refused := menu.Unlisted(c.Hosts, homeBlocked(now))
	// Hand the hosts and the refused names to a script that asked for JSON
	if asJSON {
		return writeFirewallJSON(cmd, c, refused)
	}
	out := cmd.OutOrStdout()
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(menu.HostHeader, "\t"))
	waiting, expired := false, false
	signIn := func(name string) bool {
		_, ok := c.FindSignIn(name)
		return ok
	}
	waits := func(name string) bool {
		_, set := store.Value(name)
		return !set && !signIn(name)
	}
	// Write a row per host, in the order the file holds them
	for _, h := range c.Hosts {
		value := menu.HostValue(h, waits, signIn)
		waiting = waiting || value == status.Waiting
		expired = expired || h.Expired(now) || slices.ContainsFunc(h.Secrets, func(b config.Binding) bool { return b.Expired(now) })
		fmt.Fprintln(w, strings.Join(append([]string{h.Name}, menu.Plain(menu.HostRow(h, value, now))...), "\t"))
	}
	// Hand back a table that fails to write
	if err := w.Flush(); err != nil {
		return err
	}
	// Write a row per secret binding below the hosts, where any host binds one
	if err := writeBindings(out, c, store, now); err != nil {
		return err
	}
	// Write a row per refused name below the tables, where the firewall refused any
	if err := writeBlocked(out, refused, now); err != nil {
		return err
	}
	// Leave a line between the tables and the notes below them
	if waiting || expired || len(refused) > 0 {
		fmt.Fprintln(out)
	}
	// Point the waiting secrets at the command that gives them their value
	if waiting {
		fmt.Fprintln(out, "waiting: without its value yet, give it one with echo \"$TOKEN\" | o3s secret add <name>")
	}
	// Point the expired hosts at the command that removes them
	if expired {
		fmt.Fprintln(out, "expired: past its end time, remove these with o3s firewall prune")
	}
	// Point the refused names at the command that allows them
	if len(refused) > 0 {
		fmt.Fprintf(out, "blocked: refused in the last %d days, allow these with o3s firewall add <name>\n", blocked.SpanDays)
	}
	return nil
}

// writeBindings writes a row per secret a host binds, with its rules and its end, after a line that sets the table
// apart.
func writeBindings(out io.Writer, c config.Config, store secrets.Store, now time.Time) error {
	// Write nothing where no host binds a secret
	if !slices.ContainsFunc(c.Hosts, func(h config.Host) bool { return len(h.Secrets) > 0 }) {
		return nil
	}
	fmt.Fprintln(out)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(menu.BindingHeader, "\t"))
	ins := homeSignIns(c, now)
	// Write every binding of every host, in the order the file holds them
	for _, h := range c.Hosts {
		// Write each binding with whether its secret holds a value, or a sign-in's state
		for _, b := range h.Secrets {
			_, set := store.Value(b.Name)
			fmt.Fprintln(w, strings.Join(append([]string{b.Name}, menu.Plain(menu.BindingRow(h, b, valueState(ins, b.Name, set).State, now))...), "\t"))
		}
	}
	return w.Flush()
}

// newFirewallPrune builds the command that takes every expired host off the allowlist, once the user agrees.
func newFirewallPrune() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Remove every host whose end time has come",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := workingHome()
			// Hand back a working folder that stays unknown
			if err != nil {
				return err
			}
			c, err := config.LoadToRemove(dir)
			// Hand back a home that fails to load
			if err != nil {
				return err
			}
			now := time.Now()
			out := cmd.OutOrStdout()
			dry := c
			dry.Hosts = slices.Clone(c.Hosts)
			names := dry.Prune(now)
			// Say that the expired list is empty
			if len(names) == 0 {
				fmt.Fprintln(out, "No expired host")
				return nil
			}
			fmt.Fprintf(out, "Removes the expired entries %s from %s.\n", strings.Join(names, ", "), config.File)
			ok, err := confirm(cmd.InOrStdin(), out, isTerminal(cmd.InOrStdin()), yes, "prune")
			// Hand back an answer that fails to arrive
			if err != nil {
				return err
			}
			// Leave the allowlist as it was when the user declines
			if !ok {
				fmt.Fprintln(out, "Left the allowlist as it was")
				return nil
			}
			return change(cmd, config.LoadToRemove, func(c *config.Config) error {
				// Name every host that leaves
				for _, name := range c.Prune(now) {
					fmt.Fprintf(out, "Removed %s\n", name)
				}
				return nil
			})
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "remove without asking")
	return cmd
}

// writeFirewallJSON writes the allowed hosts and the names the firewall refused as one JSON document.
func writeFirewallJSON(cmd *cobra.Command, c config.Config, refused []blocked.Name) error {
	type allowedRow struct {
		Host     string           `json:"host"`
		Ports    []int            `json:"ports"`
		Expires  string           `json:"expires,omitempty"`
		Secrets  []config.Binding `json:"secrets,omitempty"`
		NeededBy config.NeededBy  `json:"neededBy"`
	}
	doc := struct {
		Allowed []allowedRow   `json:"allowed"`
		Blocked []blocked.Name `json:"blocked"`
	}{Allowed: []allowedRow{}, Blocked: append([]blocked.Name{}, refused...)}
	// Take every allowed host
	for _, h := range c.Hosts {
		doc.Allowed = append(doc.Allowed, allowedRow{Host: h.Name, Ports: h.Ports, Expires: h.Expires, Secrets: h.Secrets, NeededBy: h.NeededBy})
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

// change applies a change to the home as the load reads it, saves it, and names how it takes effect.
func change(cmd *cobra.Command, load func(string) (config.Config, error), apply func(*config.Config) error) error {
	// Hand back a change that fails to apply or save
	if err := edit(load, apply); err != nil {
		return err
	}
	return restartStack(cmd)
}

// restartStack names how a saved change to the command's home takes effect, now that the host process reads the
// home's files as they change.
func restartStack(cmd *cobra.Command) error {
	r, err := currentHome()
	// Hand back a home that stays unknown
	if err != nil {
		return err
	}
	// Name how the change takes effect: at once where the host process runs, and once it starts otherwise
	if hostState(cmd.Context(), r) == running {
		fmt.Fprintln(cmd.OutOrStdout(), "The host process applies the change")
		return nil
	}
	fmt.Fprintln(cmd.OutOrStdout(), "The host process picks the change up when it starts")
	return nil
}

// edit applies a change to the home as the load reads it and saves it.
func edit(load func(string) (config.Config, error), apply func(*config.Config) error) error {
	dir, err := workingHome()
	// Hand back a working folder that stays unknown
	if err != nil {
		return err
	}
	c, err := load(dir)
	// Hand back a home that fails to load
	if err != nil {
		return err
	}
	// Leave the file as it was when the change fails
	if err := apply(&c); err != nil {
		return err
	}
	return c.Save(dir)
}

// allowed confirms a host with its ports, what it covers where that is more than its name, its secret where it
// carries one, and when it closes or that its end has come.
func allowed(h config.Host, now time.Time) string {
	line := fmt.Sprintf("Allowed %s:%s", h.Name, config.JoinPorts(h.Ports))
	// Name what a wildcard or a range covers
	if reading := config.Reading(h.Name); reading != h.Name {
		line += " (" + reading + ")"
	}
	// Name the builds among who the host is open for
	switch {
	case h.Needed(config.Build) && h.Needed(config.Run):
		line += " for the cage and the builds"
	case h.Needed(config.Build):
		line += " for the builds"
	}
	var with strings.Builder
	// Add every secret with where it goes, its rules and its end
	for _, b := range h.Secrets {
		fmt.Fprintf(&with, ", with %s %s", b.Name, menu.BindingReading(h, b, now))
	}
	line += with.String()
	// Add when a host with an end closes, or that its end has come
	switch {
	case h.Expired(now):
		line += ", expired"
	case h.Expires != "":
		line += ", until " + config.ClosesAt(h.Expires, now)
	}
	return line
}

// homeBlocked are the names the firewall of the home a command works on refused, none outside a home.
func homeBlocked(now time.Time) []blocked.Name {
	r, err := currentHome()
	// Name nothing outside a home
	if err != nil {
		return nil
	}
	return blockedNames(r, leftToMachine(r.Engine) != nil, now)
}

// writeBlocked writes a row per name the firewall refused, with how often and when it was last refused, after a line
// that sets the table apart, and nothing where it refused none.
func writeBlocked(out io.Writer, names []blocked.Name, now time.Time) error {
	// Write nothing where the firewall refused no name
	if len(names) == 0 {
		return nil
	}
	fmt.Fprintln(out)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(menu.BlockedHeader, "\t"))
	// Write every refused name, the most recent first
	for _, n := range names {
		fmt.Fprintln(w, strings.Join(append([]string{n.Name}, menu.Plain(menu.BlockedRow(n, now))...), "\t"))
	}
	return w.Flush()
}

// portsWord names ports after the word for one port or several.
func portsWord(ports []int) string {
	word := "port"
	// Speak of several ports in the plural
	if len(ports) > 1 {
		word = "ports"
	}
	return word + " " + config.JoinPorts(ports)
}
