package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/rights"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// newSecret builds the commands that show, store and remove the values the proxy injects.
func newSecret() *cobra.Command {
	s := group("secret", "Show, store or remove the values the proxy injects", showSecrets)
	s.AddCommand(edits(newSecretAdd()), edits(newSecretPassthrough()), edits(newSecretProtect()), edits(newSecretRm()))
	return s
}

// newSecretAdd builds the command that stores a secret's value, read from stdin.
func newSecretAdd() *cobra.Command {
	var noBindHint bool
	var target sopsTarget
	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Store a secret's value, read from stdin, or encrypt it into a SOPS file",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			// Encrypt the value into the SOPS file the user names
			if target.file != "" {
				return addSOPS(cmd, name, target)
			}
			// Turn away a project or key without the file they belong to
			if target.project != "" || target.key != "" {
				return fmt.Errorf("%w: --project and --key go with --sops", ErrUsage)
			}
			// Turn away a sign-in, which holds no value, as the host keeps its tokens
			if c, err := homeConfig(); err == nil {
				// Name the sign-in the settings hold under the name
				if _, ok := c.FindSignIn(name); ok {
					return fmt.Errorf("%w: %s is a sign-in, which holds no value, as the host keeps its tokens", ErrUsage, name)
				}
			}
			// Encrypt the value into the SOPS file the user names
			if target.file != "" {
				return addSOPS(cmd, name, target)
			}
			// Turn away a project or key without the file they belong to
			if target.project != "" || target.key != "" {
				return fmt.Errorf("%w: --project and --key go with --sops", ErrUsage)
			}
			in := cmd.InOrStdin()
			// Turn away a value typed at a terminal, so it stays out of the screen and the history
			if isTerminal(in) {
				return fmt.Errorf("%w: pipe the value on stdin, as in: echo \"$TOKEN\" | o3s secret add %s", ErrUsage, name)
			}
			value, err := io.ReadAll(in)
			// Hand back a stdin that fails to read
			if err != nil {
				return err
			}
			path, store, err := loadSecrets()
			// Hand back a secrets file that fails to load
			if err != nil {
				return err
			}
			replaced, err := store.Set(name, string(value))
			// Hand back a value the proxy would refuse
			if err != nil {
				return err
			}
			// Hand back a secrets file that fails to save
			if err := store.Save(path); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			stored := "Stored"
			// Name a value that replaced the one the secret held, keeping both values hidden
			if replaced {
				stored = "Replaced"
			}
			fmt.Fprintf(out, "%s %s\n", stored, name)
			// Name a read of the token's rights that fails, the value stored all the same
			if err := readRights(cmd.Context(), name, store); err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "Left the rights of %s unread: %v\n", name, err)
			}
			// Point a host-free name at the command that binds it, where a feature leaves the binding to the user
			if !noBindHint && len(hostsNaming(name)) == 0 {
				fmt.Fprintf(out, "Bind it to a host with: o3s firewall add <host> --secret %s\n", name)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&target.file, "sops", "", "encrypt the value into this SOPS file of a project, read with hidden input at a terminal")
	cmd.Flags().StringVar(&target.project, "project", "", "the project the SOPS file lies in, as owner/name or host/owner/name")
	cmd.Flags().StringVar(&target.key, "key", "", "the age key the SOPS file is encrypted to, the home's sole age key by default")
	cmd.Flags().BoolVar(&noBindHint, "no-bind-hint", false, "leave out the hint for a secret a feature binds next")
	_ = cmd.Flags().MarkHidden("no-bind-hint")
	return cmd
}

// newSecretRm builds the command that removes secrets' values, once the user agrees.
func newSecretRm() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <name>...",
		Short: "Remove secrets' values",
		Args:  usage(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, store, err := loadSecrets()
			// Hand back a secrets file that fails to load
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			// Name every value that leaves and the hosts that stop receiving it
			for _, name := range args {
				// Turn away a name the file lacks
				if _, ok := store.Value(name); !ok {
					return fmt.Errorf("%w %s", secrets.ErrUnknown, name)
				}
				line := "  - " + name
				// Name the hosts that stop receiving the value
				if hosts := hostsNaming(name); len(hosts) > 0 {
					line += ", " + words.JoinAnd(hosts) + " stop receiving it"
				}
				say(out, line)
			}
			ok, err := confirm(cmd.InOrStdin(), out, isTerminal(cmd.InOrStdin()), yes, "remove")
			// Hand back an answer that fails to arrive
			if err != nil {
				return err
			}
			// Leave the secrets as they were when the user declines
			if !ok {
				fmt.Fprintln(out, "Left the secrets as they were")
				return nil
			}
			// Remove every value the command names
			for _, name := range args {
				store.Remove(name)
			}
			// Hand back a secrets file that fails to save
			if err := store.Save(path); err != nil {
				return err
			}
			// Name every value that left
			for _, name := range args {
				fmt.Fprintf(out, "Removed %s\n", name)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "remove without asking")
	return cmd
}

// showSecrets writes every secret, whether it holds a value, and the hosts that carry it.
func showSecrets(cmd *cobra.Command) error {
	_, store, err := loadSecrets()
	// Hand back a secrets file that fails to load
	if err != nil {
		return err
	}
	names := store.Names()
	c, _ := homeConfig()
	// Add the names the home's hosts carry, stored or missing
	for _, h := range c.Hosts {
		names = append(names, h.SecretNames()...)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	ins := homeSignIns(c, time.Now())
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(menu.SecretHeader, "\t"))
	// Write a row per name, a sign-in with its state in place of a value
	for _, name := range names {
		_, set := store.Value(name)
		row := menu.SecretRow(set, hostsNaming(name))
		row[0] = valueState(ins, name, set)
		fmt.Fprintln(w, strings.Join(append([]string{name}, menu.Plain(row)...), "\t"))
	}
	return w.Flush()
}

// loadSecrets finds and reads the secrets file the stack mounts into the proxy.
func loadSecrets() (string, secrets.Store, error) {
	path, err := secrets.Path()
	// Hand back a secrets file whose place stays unknown
	if err != nil {
		return "", secrets.Store{}, err
	}
	store, err := secrets.Load(path)
	return path, store, err
}

// readRights reads what a secret's token may do, on the host with its real value, where a feature of the working home
// declares a read for it at a host that carries the secret, and keeps the read in the home's state folder, which the cage never mounts. A secret no
// feature declares such a read for, or one stored outside a home, reads nothing.
func readRights(ctx context.Context, name string, store secrets.Store) error {
	r, err := currentHome()
	// Read nothing outside a home
	if err != nil {
		return nil
	}
	c, err := config.Load(r.Path)
	// Hand back settings that fail to read
	if err != nil {
		return err
	}
	d, declared := c.RightsRead(name)
	value, held := store.Value(name)
	// Read nothing for a secret no feature declares a read for at a host that carries it
	if !declared || !held {
		return nil
	}
	got, err := rights.Ask(ctx, rightsClient, d.Read, d.Header, d.Link, value, time.Now())
	// Hand back a read that fails
	if err != nil {
		return err
	}
	return rights.Keep(hostd.Locate(r.Name, r.Path).Rights(), name, got)
}

// rightsClient asks a read of a token's rights within a bound, so a silent endpoint leaves the stored secret to stand,
// and follows no redirect, so the real value stays with the host that carries it.
var rightsClient = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// homeConfig reads the settings of the home the command runs in.
func homeConfig() (config.Config, error) {
	dir, err := workingHome()
	// Hand back a working folder that stays unknown
	if err != nil {
		return config.Config{}, err
	}
	return config.Load(dir)
}

// hostsNaming lists the hosts of the home that carry a secret, and an empty list outside a home.
func hostsNaming(name string) []string {
	c, err := homeConfig()
	// Hand back an empty host list outside a home
	if err != nil && errors.Is(err, config.ErrNoHome) {
		return nil
	}
	var hosts []string
	// Collect every host that carries the name
	for _, h := range c.Hosts {
		// Keep a host that carries the name
		if h.Carries(name) {
			hosts = append(hosts, h.Name)
		}
	}
	return hosts
}

// isTerminal reports whether a stream reaches a terminal.
func isTerminal(stream any) bool {
	f, ok := stream.(*os.File)
	// Read anything but a file as a pipe
	if !ok {
		return false
	}
	return term.IsTerminal(f.Fd())
}
