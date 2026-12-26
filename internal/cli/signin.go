package cli

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// newSecretPassthrough builds the command that lets a sign-in's real tokens reach the cage, once the user agrees.
func newSecretPassthrough() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "passthrough <name>",
		Short: "Let a sign-in's real tokens into the cage, where its tool holds them itself",
		Long: "Let a sign-in's real tokens into the cage, where its tool holds them itself. The proxy then keeps no token " +
			"of the sign-in on the host, while the rules of the hosts that bind it still hold. A sign-in whose tool " +
			"checks its tokens runs only this way.",
		Args: usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			o, err := homeSignIn(name)
			// Hand back a name the settings hold no sign-in under
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			// Leave a sign-in that passes its tokens through already as it is
			if o.Passthrough {
				fmt.Fprintf(out, "%s passes its real tokens through already\n", name)
				return nil
			}
			fmt.Fprintln(out, menu.PassthroughWarning(name))
			ok, err := confirm(cmd.InOrStdin(), out, isTerminal(cmd.InOrStdin()), yes, "pass its tokens through")
			// Hand back an answer that fails to arrive
			if err != nil {
				return err
			}
			// Leave the sign-in as it was when the user declines
			if !ok {
				fmt.Fprintf(out, "%s keeps its real tokens on the host\n", name)
				return nil
			}
			// Hand back a change that fails to save
			if err := edit(config.Load, func(c *config.Config) error { return c.SetPassthrough(name, true) }); err != nil {
				return err
			}
			fmt.Fprintf(out, "%s passes its real tokens through to the cage\n", name)
			return restartStack(cmd)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "pass the tokens through without asking")
	return cmd
}

// newSecretProtect builds the command that keeps a sign-in's real tokens on the host again.
func newSecretProtect() *cobra.Command {
	return &cobra.Command{
		Use:   "protect <name>",
		Short: "Keep a sign-in's real tokens on the host, turning off a sign-in whose tool checks them",
		Long: "Keep a sign-in's real tokens on the host and hand the cage stand-ins in their place. A sign-in whose tool " +
			"checks its tokens takes no stand-ins, so protect turns it off until its tokens pass through again.",
		Args: usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			o, err := homeSignIn(name)
			// Hand back a name the settings hold no sign-in under
			if err != nil {
				return err
			}
			// Hand back a change that fails to save
			if err := edit(config.Load, func(c *config.Config) error { return c.SetPassthrough(name, false) }); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), menu.Protected(name, o.StandIns()))
			return restartStack(cmd)
		},
	}
}

// homeSignIn hands back the sign-in the home's settings hold under a name, and turns away a name they hold none under.
func homeSignIn(name string) (config.OAuth, error) {
	c, err := homeConfig()
	// Hand back a home that fails to load
	if err != nil {
		return config.OAuth{}, err
	}
	o, ok := c.FindSignIn(name)
	// Turn away a name the settings hold no sign-in under
	if !ok {
		return config.OAuth{}, fmt.Errorf("%w %s", config.ErrUnknownSignIn, name)
	}
	return o, nil
}

// signIns are the sign-ins of the settings of a home, each with whether its tool takes stand-ins, whether its tokens
// pass through, and whether the home's state folder holds a grant of it.
func signIns(c config.Config, home string, now time.Time) []menu.SignIn {
	var out []menu.SignIn
	// Read every sign-in with its grant
	for _, o := range c.OAuth {
		out = append(out, menu.SignIn{
			Name: o.Name, StandIns: o.StandIns(), Passthrough: o.Passthrough,
			SignedIn: home != "" && grants.SignedIn(filepath.Join(paths.Home(home), grants.File), o.Name, now),
		})
	}
	return out
}

// homeSignIns are the sign-ins of the settings of the home a command works on, none signed in where the home stays
// unknown.
func homeSignIns(c config.Config, now time.Time) []menu.SignIn {
	r, err := currentHome()
	// Read no grant where the home stays unknown
	if err != nil {
		return signIns(c, "", now)
	}
	return signIns(c, r.Name, now)
}

// valueState is the state a name a host binds shows in place of a value: a sign-in's state, or whether the secret
// holds its value.
func valueState(ins []menu.SignIn, name string, set bool) menu.Cell {
	// Show a sign-in by its state
	for _, s := range ins {
		// Take the sign-in under the name
		if s.Name == name {
			return menu.Cell{State: s.State()}
		}
	}
	return menu.Cell{State: menu.SecretState(set)}
}
