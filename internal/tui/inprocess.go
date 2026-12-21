package tui

import (
	"bufio"
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// backPrompt asks the user to go back to the menu once a command on the terminal ends.
const backPrompt = "\npress enter to go back to the menu "

// InProcess is a runner.
var _ Runner = InProcess{}

// InProcess runs each command inside this process, for a build that starts no processes of its own.
type InProcess struct {
	// Run runs a command line on the streams given and hands back how it ended, with the reason it gives for failing
	// in its own words.
	Run func(args []string, in io.Reader, out, errOut io.Writer) (reason string, err error)
	// Exec hands the terminal to a command and calls back once the command ends, the program's own way where it is
	// left empty.
	Exec func(c tea.ExecCommand, fn tea.ExecCallback) tea.Cmd
}

// Capture runs the command with the value given on stdin, its output and its errors written to out.
func (p InProcess) Capture(args []string, stdin string, out io.Writer) error {
	_, err := p.Run(args, strings.NewReader(stdin), out, out)
	return err
}

// Terminal runs the command on the terminal and keeps the reason it gives for failing.
func (p InProcess) Terminal(args []string, done func(err error, reason string) tea.Msg) tea.Cmd {
	hand := p.Exec
	// Hand the terminal over the program's own way where the caller leaves it open
	if hand == nil {
		hand = tea.Exec
	}
	c := &inProcessCommand{run: p.Run, args: args}
	return hand(c, func(err error) tea.Msg { return done(err, c.reason) })
}

// inProcessCommand is a command that runs inside this process on the streams the program hands over.
type inProcessCommand struct {
	run         func(args []string, in io.Reader, out, errOut io.Writer) (string, error)
	args        []string
	in          io.Reader
	out, errOut io.Writer
	reason      string
}

// SetStdin takes the stream the command reads.
func (c *inProcessCommand) SetStdin(r io.Reader) { c.in = r }

// SetStdout takes the stream the command writes its output to.
func (c *inProcessCommand) SetStdout(w io.Writer) { c.out = w }

// SetStderr takes the stream the command writes its errors to.
func (c *inProcessCommand) SetStderr(w io.Writer) { c.errOut = w }

// Run runs the command, keeps its output on screen until the user presses enter, and hands back how it ended.
func (c *inProcessCommand) Run() error {
	in := bufio.NewReader(c.in)
	reason, err := c.run(c.args, in, c.out, c.errOut)
	c.reason = reason
	_, _ = io.WriteString(c.out, backPrompt)
	_, _ = in.ReadString('\n')
	return err
}
