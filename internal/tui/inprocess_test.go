package tui

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// errRefused is the failure the tests' commands end with.
var errRefused = errors.New("refused")

// echo is a command line that prints its arguments and what it reads, and fails where the first argument asks for it.
func echo(args []string, in io.Reader, out, errOut io.Writer) (string, error) {
	read, _ := io.ReadAll(in)
	_, _ = io.WriteString(out, strings.Join(args, " ")+" "+string(read))
	// Fail in the command's own words where the line asks for it
	if args[0] == "fail" {
		_, _ = io.WriteString(errOut, "error: "+errRefused.Error())
		return "error: " + errRefused.Error(), errRefused
	}
	return "", nil
}

// A command the menu captures runs inside the process with the value given on stdin, its output and its errors on
// the one writer.
func TestInProcessCapturesACommand(t *testing.T) {
	var out bytes.Buffer

	err := InProcess{Run: echo}.Capture([]string{"secret", "set", fixture.Secret}, fixture.SecretValue, &out)

	// Require the command's output with the value it read
	if want := "secret set " + fixture.Secret + " " + fixture.SecretValue; err != nil || out.String() != want {
		t.Errorf("Capture = %v, %q, want nil, %q", err, out.String(), want)
	}
}

// A captured command that fails hands back its failure, its words on the writer.
func TestInProcessCapturesAFailure(t *testing.T) {
	var out bytes.Buffer

	err := InProcess{Run: echo}.Capture([]string{"fail"}, "", &out)

	// Require the failure and its words
	if !errors.Is(err, errRefused) || !strings.Contains(out.String(), "error: "+errRefused.Error()) {
		t.Errorf("Capture = %v, %q, want %v with its words", err, out.String(), errRefused)
	}
}

// A command that needs the terminal runs on the streams the program hands over, keeps its output on screen until
// the user presses enter, and calls back with its end and the reason it gave.
func TestInProcessHandsTheTerminalToACommand(t *testing.T) {
	// Hand the terminal to a command that succeeds and to one that fails
	for _, tc := range []struct {
		name   string
		args   []string
		err    error
		reason string
	}{
		{"a success", []string{"cage", "shell"}, nil, ""},
		{"a failure", []string{"fail"}, errRefused, "error: " + errRefused.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			var ended endMsg
			r := InProcess{Run: echo, Exec: func(c tea.ExecCommand, fn tea.ExecCallback) tea.Cmd {
				c.SetStdin(strings.NewReader("\n"))
				c.SetStdout(&out)
				c.SetStderr(&out)
				return func() tea.Msg { return fn(c.Run()) }
			}}

			msg := r.Terminal(tc.args, func(err error, reason string) tea.Msg { return endMsg{err: err, reason: reason} })()
			ended, _ = msg.(endMsg)

			// Require the end and reason the command gave
			if !errors.Is(ended.err, tc.err) || ended.reason != tc.reason {
				t.Errorf("ended = %v, %q, want %v, %q", ended.err, ended.reason, tc.err, tc.reason)
			}
			// Require the prompt back to the menu after the command's output
			if !strings.HasSuffix(out.String(), backPrompt) {
				t.Errorf("terminal shows %q, want it to end in %q", out.String(), backPrompt)
			}
		})
	}
}
