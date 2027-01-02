package cli

import (
	"context"
	"errors"
	"fmt"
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

// newSecretAdd builds the command that stores a secret's value, read from stdin, with what it is for, where to renew it
// and when it ends.
func newSecretAdd() *cobra.Command {
	var noBindHint bool
	var target sopsTarget
	var about renewal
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
			// Turn away a renewal whose fields break their rules
			if err := about.check(cmd); err != nil {
				return err
			}
			in := cmd.InOrStdin()
			// Turn away a value typed at a terminal, so it stays out of the screen and the history, where no renewal asks
			// for it hidden
			if isTerminal(in) && !about.renew {
				return fmt.Errorf("%w: pipe the value on stdin, as in: echo \"$TOKEN\" | o3s secret add %s, or renew it with --renew", ErrUsage, name)
			}
			// Point the user at the page that renews the secret, filled in with what the features need
			if about.renew {
				// Hand back a renewal without a page to renew at
				if err := about.point(cmd, name); err != nil {
					return err
				}
			}
			value, err := readRenewed(cmd, name, about.renew)
			// Hand back a stdin that fails to read
			if err != nil {
				return err
			}
			path, store, err := loadSecrets()
			// Hand back a secrets file that fails to load
			if err != nil {
				return err
			}
			replaced, err := store.Set(name, value)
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
			got, err := readRights(cmd.Context(), name, store)
			// Name a read of the token's rights that fails, the value stored all the same
			if err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "Left the rights of %s unread: %v\n", name, err)
			}
			// Hand back what the home keeps of the secret that fails to save
			if err := about.keep(cmd, name, got); err != nil {
				return err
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
	cmd.Flags().StringVar(&about.describe, "describe", "", "what the secret is for, kept in the home's dev container config")
	cmd.Flags().StringVar(&about.link, "link", "", "the page that renews the secret, kept in the home's dev container config")
	cmd.Flags().StringVar(&about.expires, "expires", "", "the day the secret ends, as YYYY-MM-DD in UTC")
	cmd.Flags().BoolVar(&about.renew, "renew", false, "print the page that renews the secret, filled in, then read the new value hidden at a terminal")
	cmd.Flags().IntVar(&about.days, "days", renewDays, "how many days a renewed secret lasts, which names the day it ends")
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
			// Hand back what the home keeps of the secrets that fails to drop
			if err := forget(args); err != nil {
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

// showSecrets writes every secret, whether it holds a value, when it ends, and the hosts that carry it.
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
		row := menu.SecretRow(menu.Secret{Name: name, Set: set, Expires: c.Secrets[name].Expires}, hostsNaming(name), time.Now())
		// Show a sign-in by its own row, whose tokens the host renews
		if i := slices.IndexFunc(ins, func(s menu.SignIn) bool { return s.Name == name }); i >= 0 {
			row = menu.SignInRow(ins[i], hostsNaming(name))
		}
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
// declares a read for it at a host that carries the secret, keeps the read in the home's state folder, which the cage
// never mounts, and hands it back. A secret no feature declares such a read for, or one stored outside a home, reads
// nothing.
func readRights(ctx context.Context, name string, store secrets.Store) (read, error) {
	r, err := currentHome()
	// Read nothing outside a home
	if err != nil {
		return read{}, nil
	}
	c, err := config.Load(r.Path)
	// Hand back settings that fail to read
	if err != nil {
		return read{}, err
	}
	d, declared := c.RightsRead(name)
	value, held := store.Value(name)
	// Read nothing for a secret no feature declares a read for at a host that carries it
	if !declared || !held {
		return read{}, nil
	}
	got, err := rights.Ask(ctx, rightsClient, d.Read, d.Header, d.Link, value, time.Now())
	// Hand back a read that fails
	if err != nil {
		return read{}, err
	}
	return read{Rights: got, need: d.Needed(), done: true}, rights.Keep(hostd.Locate(r.Name, r.Path).Rights(), name, got)
}

// read is what the host's read of a secret's rights found, beside what the features need, and whether a read came.
type read struct {
	rights.Rights
	need []string
	done bool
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
