package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// InProcess runs the menu's commands as calls into this binary's own code, one at a time, for a menu that runs where
// the binary starts no process of itself, as on a page that embeds it.
type InProcess struct {
	// Context is what every command runs within.
	Context context.Context
}

// Capture runs a command with the value given on stdin, writes what it prints to out, and hands back how it ended.
func (p InProcess) Capture(args []string, stdin string, out io.Writer) error {
	code, _ := run(p.Context, onTheHome(args), Streams{In: strings.NewReader(stdin), Out: out, Err: out})
	return exited(code)
}

// Terminal hands the terminal to a command and calls back with how it ended and the failure it printed.
func (p InProcess) Terminal(args []string, done func(err error, reason string) tea.Msg) tea.Cmd {
	c := &terminalCall{ctx: p.Context, args: onTheHome(args)}
	return tea.Exec(c, func(err error) tea.Msg { return done(err, c.reason) })
}

// exited is how a command with the exit code ended: nil for success, and the code otherwise.
func exited(code int) error {
	// Report success
	if code == 0 {
		return nil
	}
	return fmt.Errorf("exit status %d", code)
}

// terminalCall is one command the terminal is handed to, which keeps its output on screen until the user goes back.
type terminalCall struct {
	ctx      context.Context
	args     []string
	in       io.Reader
	out, err io.Writer
	// reason is the failure the command printed.
	reason string
}

// SetStdin takes the terminal's input.
func (c *terminalCall) SetStdin(r io.Reader) { c.in = r }

// SetStdout takes the terminal's output.
func (c *terminalCall) SetStdout(w io.Writer) { c.out = w }

// SetStderr takes the terminal's error output.
func (c *terminalCall) SetStderr(w io.Writer) { c.err = w }

// Run runs the command on the terminal, then waits for Enter, so the user reads its output before the menu returns.
func (c *terminalCall) Run() error {
	code, err := run(c.ctx, c.args, Streams{In: c.in, Out: c.out, Err: c.err})
	// Keep the failure the command printed
	if err != nil {
		c.reason = "error: " + err.Error()
	}
	fmt.Fprint(c.out, "\npress enter to go back to the menu ")
	_, _ = bufio.NewReader(c.in).ReadString('\n')
	return exited(code)
}
