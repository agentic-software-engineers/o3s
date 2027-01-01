package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// inCage reaches a home's cage wherever it runs: it runs commands there and hands the home's files there once they
// change.
type inCage interface {
	// run runs a command in the cage, its stderr on stderr, and hands back its stdout and exit code.
	run(cmd *cobra.Command, args ...string) (string, int, error)
	// pipe runs a command in the cage with its stdin from a reader, its stderr on stderr, and hands back its stdout and
	// exit code.
	pipe(cmd *cobra.Command, stdin io.Reader, args ...string) (string, int, error)
	// told runs a command in the cage, its stderr on stderr, and hands back its stdout, what it told on stderr and its
	// exit code, so the caller reads why it failed.
	told(cmd *cobra.Command, args ...string) (string, string, int, error)
	// land hands the home's files to where the cage runs.
	land(ctx context.Context) error
}

// cageOf reaches the cage of a home: through the o3s in the home's running VM for a home in one, and through the cage it
// raises on this machine otherwise.
func cageOf(cmd *cobra.Command, r homes.Record) (inCage, error) {
	// Raise the cage of a home on this machine
	if !r.Driven() {
		return raise(cmd, r)
	}
	m, err := managed(r)
	// Hand back a VM out of reach
	if err != nil {
		return nil, err
	}
	state, err := m.state(cmd.Context())
	// Hand back a VM whose state stays unknown
	if err != nil {
		return nil, err
	}
	// Point a VM that stays down at what starts it
	if state != vmstate.Running {
		return nil, notRunning(m.name, state)
	}
	return guestCage{m}, nil
}

// land leaves the home's files where they are, since the cage on this machine reads them in place.
func (c cage) land(context.Context) error {
	return nil
}

// guestCage is the cage of a home in its VM, reached through the o3s the VM runs.
type guestCage struct {
	m machine
}

// run runs a command in the cage through the o3s the VM runs, its stderr on stderr, and hands back its stdout and exit
// code.
func (g guestCage) run(cmd *cobra.Command, args ...string) (string, int, error) {
	return g.pipe(cmd, nil, args...)
}

// pipe runs a command in the cage through the o3s the VM runs, with its stdin from a reader, its stderr on stderr, and
// hands back its stdout and exit code.
func (g guestCage) pipe(cmd *cobra.Command, stdin io.Reader, args ...string) (string, int, error) {
	return g.exec(cmd, stdin, cmd.ErrOrStderr(), args...)
}

// told runs a command in the cage through the o3s the VM runs, its stderr on stderr, and hands back its stdout, what it
// told on stderr and its exit code.
func (g guestCage) told(cmd *cobra.Command, args ...string) (string, string, int, error) {
	var errOut bytes.Buffer
	out, code, err := g.exec(cmd, nil, io.MultiWriter(cmd.ErrOrStderr(), &errOut), args...)
	return out, errOut.String(), code, err
}

// exec runs a command in the cage through the o3s the VM runs, with its stdin from a reader and its stderr on the
// writer, and hands back its stdout and exit code.
func (g guestCage) exec(cmd *cobra.Command, stdin io.Reader, errOut io.Writer, args ...string) (string, int, error) {
	var out bytes.Buffer
	line := g.m.guest(append([]string{"cage", "exec", "--"}, args...)...)
	err := g.m.d.Exec(cmd.Context(), g.m.name, stdin, &out, errOut, line...)
	// Hand back the exit code of a command that ran and failed
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return out.String(), exit.ExitCode(), nil
	}
	return out.String(), 0, err
}

// land pushes the home's files into the VM.
func (g guestCage) land(ctx context.Context) error {
	return g.m.push(ctx)
}

// newCageExec builds the command the o3s on the host runs in a home's VM to run a command in the cage there, failing
// with the command's own exit code.
func newCageExec() *cobra.Command {
	return &cobra.Command{
		Use:    "exec -- <command> [args...]",
		Short:  "Run a command inside the home's cage",
		Hidden: true,
		Args:   usage(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			c, err := raise(cmd, r)
			// Hand back a cage that fails to come up
			if err != nil {
				return err
			}
			line := c.exec(args...)
			run := exec.CommandContext(cmd.Context(), line[0], line[1:]...) //nolint:gosec // o3s runs the devcontainer CLI it found, with the command its caller names
			run.Stdin, run.Stdout, run.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
			err = run.Run()
			// Fail with the exit code of a command that ran and failed
			if exit, ok := errors.AsType[*exec.ExitError](err); ok {
				return errExit{code: exit.ExitCode()}
			}
			return err
		},
	}
}
