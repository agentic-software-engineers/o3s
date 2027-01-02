package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/sshagent"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// reportWait bounds the report of the shell's agent to the home's host process, which every command sends in passing.
const reportWait = time.Second

// errNoUserAgent reports a shell whose SSH agent stays out of reach.
var errNoUserAgent = errors.New("no SSH agent in this shell, start one or connect with ssh -A, then add the key with ssh-add")

// newKey builds the commands that show, bind, open and take off the keys the home holds.
func newKey() *cobra.Command {
	var asJSON bool
	k := group("key", "Show, bind, open or remove the keys the home holds", func(cmd *cobra.Command) error {
		return showKeys(cmd, asJSON)
	})
	k.Flags().BoolVar(&asJSON, "json", false, "write the keys as JSON")
	k.AddCommand(edits(newKeyAdd()), edits(newKeyRm()), edits(newKeyOpen()))
	return k
}

// newKeyAdd builds the command that binds a key in the user's agent to the hosts it logs in to and the namespaces it
// signs in.
func newKeyAdd() *cobra.Command {
	b := config.KeyBinding{Kind: config.KeySSH}
	var age bool
	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Bind a key in your SSH agent, by its comment or SHA256 fingerprint, to hosts and namespaces, or make an age key",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			b.Name = args[0]
			// Make an age key on this machine
			if age {
				return addAgeKey(cmd, b)
			}
			// Turn away a key bound to nothing
			if len(b.Destinations) == 0 && len(b.Namespaces) == 0 {
				return fmt.Errorf("%w: bind %s to a host with --host or a namespace with --sign", ErrUsage, b.Name)
			}
			c, err := homeConfig()
			// Hand back a home that fails to load
			if err != nil {
				return err
			}
			known, bound := c.FindKey(b.Name)
			// Turn away a key of another kind under the name
			if bound && known.Kind != config.KeySSH {
				return fmt.Errorf("%s is an %s key, and --host and --sign bind SSH keys alone", b.Name, known.Kind)
			}
			// Find the one key a new name stands for in the user's agent, which the binding keeps by its fingerprint
			if !bound {
				b.Fingerprint, err = inUserAgent(cmd.Context(), b.Name)
				// Turn away a key the user's agent lacks, or a comment several of its keys share
				if err != nil {
					return err
				}
			}
			files := sshagent.KnownHostsFiles()
			// Turn away a host whose key this machine has never seen
			for _, d := range b.Destinations {
				// Point at the first login that lists the host's key
				if config.CheckDestination(d) == nil && !sshagent.Listed(files, d) {
					return fmt.Errorf("no host key for %s in your known_hosts, connect once from this machine with ssh %s", d, d)
				}
			}
			out := cmd.OutOrStdout()
			return change(cmd, config.Load, func(c *config.Config) error {
				added, err := c.BindKey(b)
				// Hand back a binding the home turns away
				if err != nil {
					return err
				}
				k, _ := c.FindKey(b.Name)
				verb := "Bound"
				// Name a key the binding widened
				if !added {
					verb = "Widened"
				}
				fmt.Fprintf(out, "%s %s: %s\n", verb, k.Name, reach(k))
				return nil
			})
		},
	}
	cmd.Flags().StringSliceVar(&b.Destinations, "host", nil, "a host the key logs in to as any user, as known_hosts lists it, or user@host for that user alone, repeatable")
	cmd.Flags().StringSliceVar(&b.Namespaces, "sign", nil, "a namespace the key signs in, git for commits, repeatable")
	cmd.Flags().BoolVar(&age, "age", false, "make an age key on this machine, which decrypts the home's SOPS files there")
	return cmd
}

// sshKey turns away a name the home holds an age key under, naming what binds SSH keys alone.
func sshKey(name, what string) error {
	c, err := homeConfig()
	// Hand back a home that fails to load
	if err != nil {
		return err
	}
	k, ok := c.FindKey(name)
	// Name the age key the action leaves alone
	if ok && k.Kind != config.KeySSH {
		return fmt.Errorf("%s is an %s key, and %s SSH keys alone", name, k.Kind, what)
	}
	return nil
}

// reach says where a key logs in and what it signs, or names its kind for a key other than an SSH key.
func reach(k config.Key) string {
	// Name a key that binds no hosts or namespaces by its kind
	if k.Kind != config.KeySSH {
		return "an " + string(k.Kind) + " key"
	}
	var parts []string
	// Name the hosts the key logs in to
	if len(k.Destinations) > 0 {
		parts = append(parts, "logs in to "+words.JoinAnd(k.Destinations))
	}
	// Name the namespaces the key signs in
	if len(k.Namespaces) > 0 {
		parts = append(parts, "signs in "+words.JoinAnd(k.Namespaces))
	}
	return strings.Join(parts, ", ")
}

// inUserAgent finds the one key the shell's agent holds by the name, its comment or its fingerprint, and hands back
// its fingerprint.
func inUserAgent(ctx context.Context, name string) (string, error) {
	keys, err := userAgentKeys(ctx)
	// Hand back an agent out of reach
	if err != nil {
		return "", err
	}
	var found []string
	// Take the fingerprint of every key the name fits
	for _, k := range keys {
		pub, err := ssh.ParsePublicKey(k.Blob)
		// Pass over a key that fails to read
		if err != nil {
			continue
		}
		fp := ssh.FingerprintSHA256(pub)
		// Take a key whose comment or fingerprint is the name, once
		if (k.Comment == name || fp == name) && !slices.Contains(found, fp) {
			found = append(found, fp)
		}
	}
	// Name a key the agent lacks, and a comment several keys share
	switch {
	case len(found) == 0:
		return "", fmt.Errorf("%w %s in your SSH agent, list its keys with ssh-add -l", config.ErrUnknownKey, name)
	case len(found) > 1:
		return "", fmt.Errorf("several keys in your SSH agent go by %s, name one by its SHA256 fingerprint from ssh-add -l", name)
	}
	return found[0], nil
}

// userAgentKeys lists the keys of the agent the shell names, Windows' own agent from a shell in WSL without one.
func userAgentKeys(ctx context.Context) ([]*agent.Key, error) {
	named := theShellsAgent()
	// Read Windows' agent through its relay
	if named.Pipe != "" {
		keys, err := sshagent.ListPipe(ctx, named.Pipe, named.Relay)
		// Point a shell whose Windows side holds no agent at one, with the reason the relay gave
		if err != nil {
			return nil, fmt.Errorf("%w: %s through %s: %w", errNoUserAgent, named.Pipe, named.Relay, err)
		}
		return keys, nil
	}
	// Point a shell without an agent at one
	if named.Path == "" {
		return nil, errNoUserAgent
	}
	d := net.Dialer{Timeout: reportWait}
	c, err := d.DialContext(ctx, "unix", named.Path)
	// Point a shell whose agent is gone at one
	if err != nil {
		return nil, errNoUserAgent
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(reportWait))
	return agent.NewClient(c).List()
}

// newKeyRm builds the command that takes a key off the home, once the user agrees.
func newKeyRm() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <name>",
		Short: "Take a key off the home, leaving the key itself where it is",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			c, err := homeConfig()
			// Hand back a home that fails to load
			if err != nil {
				return err
			}
			k, ok := c.FindKey(name)
			// Turn away a key the home binds nowhere
			if !ok {
				return fmt.Errorf("%w %s, list the keys with o3s key", config.ErrUnknownKey, name)
			}
			out := cmd.OutOrStdout()
			say(out, "  - "+k.Name+", "+reach(k))
			ok, err = confirm(cmd.InOrStdin(), out, isTerminal(cmd.InOrStdin()), yes, "remove")
			// Hand back an answer that fails to arrive
			if err != nil {
				return err
			}
			// Leave the keys as they were when the user declines
			if !ok {
				fmt.Fprintln(out, "Left the keys as they were")
				return nil
			}
			err = change(cmd, config.Load, func(c *config.Config) error {
				// Hand back a key gone meanwhile
				if err := c.UnbindKey(name); err != nil {
					return err
				}
				fmt.Fprintf(out, "Removed %s\n", name)
				return nil
			})
			// Close the key's windows in the host process, where the key is gone and it runs
			if err == nil && k.Fingerprint != "" {
				closeWindows(cmd.Context(), k.Fingerprint)
			}
			return err
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "remove without asking")
	return cmd
}

// newKeyOpen builds the command that opens a key's window toward a host or in a namespace ahead of time.
func newKeyOpen() *cobra.Command {
	var host, ns, forValue string
	cmd := &cobra.Command{
		Use:   "open <name>",
		Short: "Let a key log in to a host or sign in a namespace without asking, for a while",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Turn away a window toward both a host and a namespace, or neither
			if (host == "") == (ns == "") {
				return fmt.Errorf("%w: open %s toward one host with --host or in one namespace with --sign", ErrUsage, args[0])
			}
			// Turn away a key of another kind under the name
			if err := sshKey(args[0], "windows open for"); err != nil {
				return err
			}
			span, err := parseFor(forValue)
			// Hand back a span that fails to read
			if err != nil {
				return err
			}
			r, err := currentHome()
			// Hand back a home that stays unknown
			if err != nil {
				return err
			}
			// Point at the host process the window opens in
			if hostState(cmd.Context(), r) != running {
				return fmt.Errorf("the host process is down, so no window opens, start it with %s", homeCommand(r, "host start"))
			}
			win := approval.Window{Key: args[0], Destination: host, Namespace: ns}
			open, err := hostd.OpenWindow(cmd.Context(), hostd.Locate(r.Name, r.Path).Control(), win, span)
			// Hand back a window the host process turned away
			if err != nil {
				return err
			}
			now := time.Now()
			fmt.Fprintf(cmd.OutOrStdout(), "Opened %s toward %s until %s\n", args[0], host+ns, config.ClosesAt(config.EndTime(open.Until), now))
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "host", "", "the host the key logs in to without asking")
	cmd.Flags().StringVar(&ns, "sign", "", "the namespace the key signs in without asking, git for commits")
	cmd.Flags().StringVar(&forValue, "for", "1h", "how long the window stays open, as seconds or a duration like 20m or 1h")
	return cmd
}

// closeWindows asks the home's host process to close every window of the key with the fingerprint. A host process
// that is down holds no windows, since they live in its memory alone.
func closeWindows(ctx context.Context, fingerprint string) {
	r, err := currentHome()
	// Leave the windows to a home that stays unknown
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, reportWait)
	defer cancel()
	_ = hostd.CloseWindows(ctx, hostd.Locate(r.Name, r.Path).Control(), fingerprint)
}

// homeKeys lists the keys the home binds, with whether one of the user's agents the host process knows holds each and
// the windows open for it, each unknown while the host process is down.
func homeKeys(ctx context.Context, c config.Config) []menu.BoundKey {
	var out []menu.BoundKey
	// Start every key as the settings bind it, its state unknown
	for _, k := range c.Keys {
		out = append(out, menu.BoundKey{Key: k, Agent: status.Unknown})
	}
	r, err := currentHome()
	// Leave the states unknown outside a home
	if err != nil {
		return out
	}
	withRecipients(out, r.Name)
	states, err := keyStates(ctx, r)
	// Leave the states unknown while the host process stays silent
	if err != nil {
		return out
	}
	// Take each key's state from the host process
	for i, k := range out {
		j := slices.IndexFunc(states, func(s hostd.KeyState) bool { return s.Name == k.Name })
		// Leave a key the host process has yet to read unknown
		if j < 0 {
			continue
		}
		out[i].Agent = status.Missing
		// Name a key one of the user's agents holds
		if states[j].Held {
			out[i].Agent = status.Ready
		}
		// Name each open window by its target
		for _, o := range states[j].Windows {
			out[i].Open = append(out[i].Open, menu.KeyWindow{Target: o.Destination + o.Namespace, Until: o.Until})
		}
	}
	return out
}

// keyJSON is a key as scripts read it.
type keyJSON struct {
	config.Key
	Agent     status.Word  `json:"agent"`
	Recipient string       `json:"recipient,omitempty"`
	Windows   []windowJSON `json:"windows"`
}

// windowJSON is an open window as scripts read it.
type windowJSON struct {
	Target string    `json:"target"`
	Until  time.Time `json:"until"`
}

// showKeys writes every key the home binds, with its agent, destinations, namespaces and open windows.
func showKeys(cmd *cobra.Command, asJSON bool) error {
	c, err := homeConfig()
	// Hand back a home that fails to load
	if err != nil {
		return err
	}
	keys := homeKeys(cmd.Context(), c)
	// Hand the keys to a script that asked for JSON
	if asJSON {
		out := make([]keyJSON, len(keys))
		// Write each key with its windows
		for i, k := range keys {
			out[i] = keyJSON{Key: k.Key, Agent: k.Agent, Recipient: k.Recipient, Windows: []windowJSON{}}
			// Write each window by its target
			for _, w := range k.Open {
				out[i].Windows = append(out[i].Windows, windowJSON(w))
			}
		}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	now := time.Now()
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(menu.KeyHeader, "\t"))
	missing := false
	// Write a row per key
	for _, k := range keys {
		missing = missing || k.Agent == status.Missing
		fmt.Fprintln(w, strings.Join(append([]string{k.Name}, menu.Plain(menu.KeyRow(k, now))...), "\t"))
	}
	// Hand back a table that fails to write
	if err := w.Flush(); err != nil {
		return err
	}
	// Point a key no agent holds at the shell that has it
	if missing {
		fmt.Fprintln(cmd.OutOrStdout(), "\nmissing: "+sshagent.ErrNoAgent.Error())
	}
	return nil
}

// reportAgent tells the home's host process of the agent the shell names, so the cage's signatures reach the user's
// newest agent. It stays quiet where the shell names none or the host process is out of reach.
func reportAgent(ctx context.Context) {
	// Leave the host process alone where the shell names no agent and reaches no Windows side
	if os.Getenv("SSH_AUTH_SOCK") == "" && os.Getenv(wslDistro) == "" {
		return
	}
	r, err := currentHome()
	// Leave the host process alone outside a home
	if err != nil {
		return
	}
	reportAgentTo(ctx, r)
}

// reportAgentTo tells the host process of the home of the agent the shell names, and stays quiet where the shell names
// none or the host process is out of reach.
func reportAgentTo(ctx context.Context, r homes.Record) {
	reported := shellAgent(r)
	// Leave a home in its VM to the host, and a shell without an agent to itself
	if reported == (hostd.Agent{}) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, reportWait)
	defer cancel()
	_, _ = hostd.ReportAgent(ctx, hostd.Locate(r.Name, r.Path).Control(), reported)
}

// keyStates asks the home's host process for its key states. Where the shell names an agent, it reports the agent and
// takes the states the report answers with, so the keys the agent holds show as held. Where the report is turned away
// or the shell names none, it asks for the states as they stand.
func keyStates(ctx context.Context, r homes.Record) ([]hostd.KeyState, error) {
	control := hostd.Locate(r.Name, r.Path).Control()
	// Report the shell's agent and take the states its report answers with
	if reported := shellAgent(r); reported != (hostd.Agent{}) {
		// Hand back the states the report answers with
		if states, err := hostd.ReportAgent(ctx, control, reported); err == nil {
			return states, nil
		}
	}
	return hostd.KeyStates(ctx, control)
}

// wslDistro is the variable WSL names the shell's distribution in, which tells a shell with a Windows side.
const wslDistro = "WSL_DISTRO_NAME"

// shellAgent is the shell's agent the home's host process takes, and empty where the home lives in its VM, whose host
// holds the user's agents in its own shells.
func shellAgent(r homes.Record) hostd.Agent {
	// Leave a home in its VM to the host
	if r.Guest {
		return hostd.Agent{}
	}
	return theShellsAgent()
}

// theShellsAgent is the agent the shell names: its socket, and in WSL without one, Windows' own agent through the
// Windows PowerShell on the shell's path. It is empty where the shell names neither.
func theShellsAgent() hostd.Agent {
	// Take the socket the shell names
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		return hostd.Agent{Path: sock}
	}
	// Leave a shell without a Windows side to itself
	if os.Getenv(wslDistro) == "" {
		return hostd.Agent{}
	}
	relay, err := exec.LookPath(sshagent.Relay)
	// Leave a shell whose path reaches no Windows PowerShell to itself
	if err != nil {
		return hostd.Agent{}
	}
	relay, err = filepath.Abs(relay)
	// Leave a relay whose full path stays unknown to itself
	if err != nil {
		return hostd.Agent{}
	}
	return hostd.Agent{Pipe: sshagent.WindowsPipe, Relay: relay}
}
