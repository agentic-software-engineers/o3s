package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// newAutostart builds the commands that have the home start at boot, and leave its start to the user again.
func newAutostart() *cobra.Command {
	c := &cobra.Command{
		Use:   "autostart",
		Short: "Start the home at boot, or leave its start to you",
	}
	c.AddCommand(newAutostartDisable(), newAutostartEnable())
	return c
}

// newAutostartEnable builds the command that has the home start at boot.
func newAutostartEnable() *cobra.Command {
	var named bool
	c := &cobra.Command{
		Use:   "enable",
		Short: "Start the home at boot, before anyone logs in",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := currentHome()
			// Hand back a home that stays unknown
			if err != nil {
				return err
			}
			s := steps{out: cmd.OutOrStdout(), named: named}
			s.start(menu.StepBoot)
			return startAtBoot(cmd, r, s)
		},
	}
	c.Flags().BoolVar(&named, strings.TrimPrefix(menu.StepsFlag, "--"), false, "name each step on a line of its own as it starts")
	_ = c.Flags().MarkHidden(strings.TrimPrefix(menu.StepsFlag, "--"))
	return c
}

// newAutostartDisable builds the command that leaves the home's start to the user, the lingering kept for the other
// units that may rely on it.
func newAutostartDisable() *cobra.Command {
	return &cobra.Command{
		Use:   "disable",
		Short: "Leave the home's start to o3s cage start",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := currentHome()
			// Hand back a home that stays unknown
			if err != nil {
				return err
			}
			r.Boot = false
			// Hand back a choice that stays unrecorded
			if err := homes.Save(r); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "The home %s starts with %s\n", r.Name, homeCommand(r, "cage start"))
			return nil
		},
	}
}

// startAtBoot records a home's start at boot, logind keeping the user's manager running from boot. Where logind leaves
// that to an administrator, it takes the administrator's step on a terminal, and otherwise reports the step waiting on
// it where the caller asks for the steps and names it in a warning elsewhere.
func startAtBoot(cmd *cobra.Command, r homes.Record, s steps) error {
	// Turn away a home inside its VM, which its host starts
	if r.Guest {
		return fmt.Errorf("the host starts this home at boot, run %s on the host", homeCommand(r, "autostart enable"))
	}
	l, err := supervise.NewLinger()
	// Hand back a system whose homes start at the user's login alone
	if err != nil {
		return err
	}
	step := l.Enable(cmd.Context())
	// Take the administrator's step on a terminal, where sudo asks for the password
	if step != "" && isTerminal(cmd.InOrStdin()) && l.Grant(cmd.Context()) == nil {
		step = ""
	}
	r.Boot = true
	// Hand back a choice that stays unrecorded
	if err := homes.Save(r); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "The home %s starts at boot\n", r.Name)
	// Name the administrator's step where logind leaves the lingering to one, as a wait where the caller asks for steps
	switch {
	case step != "" && s.named:
		s.wait(menu.StepBoot, step)
	case step != "":
		warn(cmd.ErrOrStderr(), "your user's manager runs from your login, run %s so it runs from boot", step)
	}
	return nil
}

// bootStart is the start a home recorded for boot gets from its host process: its VM and the cage there for a home in
// its VM, and its cage on this machine otherwise, each kept to the cage the home's stack as it stands made. A start
// that fails comes back with what it said.
func bootStart(r homes.Record) func(context.Context) error {
	return func(ctx context.Context) error {
		var said bytes.Buffer
		cmd := &cobra.Command{}
		cmd.SetContext(ctx)
		cmd.SetIn(strings.NewReader(""))
		cmd.SetOut(&said)
		cmd.SetErr(&said)
		err := startHome(cmd, r)
		// Hand back a start that fails along with what it said
		if err != nil && said.Len() > 0 {
			return fmt.Errorf("%w: %s", err, bytes.TrimSpace(said.Bytes()))
		}
		return err
	}
}

// startHome starts a home's VM and the cage there for a home in its VM, and its cage on this machine otherwise, each
// kept to the cage the home's stack as it stands made. An engine or a hypervisor that stays out of reach yet marks the
// start as one to try again.
func startHome(cmd *cobra.Command, r homes.Record) error {
	// Start the VM of a home that lives in one, and the cage there
	if r.Driven() {
		m, err := managed(r)
		// Hand back an engine whose driver this system lacks
		if err != nil {
			return err
		}
		// Mark a hypervisor whose needs the machine meets later in its boot
		if err := vm.Check(m.d); err != nil {
			return fmt.Errorf("%w: %w", hostd.ErrNotReady, err)
		}
		// Mark a VM whose driver stays silent
		if _, err := m.d.Status(cmd.Context(), m.name); err != nil {
			return fmt.Errorf("%w: %w", hostd.ErrNotReady, err)
		}
		return m.resume(cmd)
	}
	// Mark an engine that stays out of reach yet, apart from one too old for the stack
	if err := host.CheckEngine(cmd.Context()); err != nil && !errors.Is(err, host.ErrOldEngine) {
		return fmt.Errorf("%w: %w", hostd.ErrNotReady, err)
	}
	return startCage(cmd, r, true)
}
