package cli

import (
	"bytes"
	"strings"
	"testing"
)

// A command run in-process prints what it prints as a process would, and a failing one names its failure and ends
// with its exit code.
func TestInProcessCapturesACommand(t *testing.T) {
	p := InProcess{Context: t.Context()}
	var ok, bad bytes.Buffer

	okErr := p.Capture([]string{"--version"}, "", &ok)
	badErr := p.Capture([]string{"no-such-command"}, "", &bad)

	// Require the version printed, and the failure named with the usage exit code
	if okErr != nil || !strings.Contains(ok.String(), version()) || badErr == nil || badErr.Error() != "exit status 2" || !strings.HasPrefix(bad.String(), "error: ") {
		t.Errorf("--version = %v, %q; no-such-command = %v, %q; want the version, then exit status 2 and its error", okErr, ok.String(), badErr, bad.String())
	}
}

// A command handed the terminal keeps its output on screen until Enter, and keeps the failure it printed.
func TestInProcessHoldsTheTerminalUntilEnter(t *testing.T) {
	c := &terminalCall{ctx: t.Context(), args: []string{"no-such-command"}}
	var out bytes.Buffer
	c.SetStdin(strings.NewReader("\n"))
	c.SetStdout(&out)
	c.SetStderr(&out)

	err := c.Run()

	// Require the failure kept and the wait for Enter shown after the output
	if err == nil || !strings.HasPrefix(c.reason, "error: ") || !strings.HasSuffix(out.String(), "press enter to go back to the menu ") {
		t.Errorf("Run() = %v, reason %q, output %q, want a failure, its reason and the wait for Enter", err, c.reason, out.String())
	}
}
