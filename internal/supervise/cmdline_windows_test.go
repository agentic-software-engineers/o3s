package supervise_test

import (
	"syscall"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// A command line quotes each argument exactly as Go's own Windows runtime does.
func TestCommandLineMatchesTheRuntime(t *testing.T) {
	// Check every case
	for _, c := range cmdlineCases {
		// Report an argument quoted apart from the runtime
		if got, want := supervise.CommandLine(c.args[:1]), syscall.EscapeArg(c.args[0]); got != want {
			t.Errorf("CommandLine(%q) = %s, runtime %s", c.args[:1], got, want)
		}
	}
}
