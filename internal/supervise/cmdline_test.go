package supervise_test

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// cmdlineCases pair arguments with the command line Windows programs read them back from.
var cmdlineCases = []struct {
	args []string
	want string
}{
	{[]string{"--home", "dev"}, `--home dev`},
	{[]string{""}, `""`},
	{[]string{`C:\Program Files\o3s.exe`}, `"C:\Program Files\o3s.exe"`},
	{[]string{`C:\state\`}, `C:\state\`},
	{[]string{`C:\state dir\`}, `"C:\state dir\\"`},
	{[]string{`say "hi"`}, `"say \"hi\""`},
	{[]string{`a\"b`}, `a\\\"b`},
	{[]string{"tab\there"}, "\"tab\there\""},
}

// A command line carries every argument so that a Windows program reads each back as it was.
func TestCommandLineQuotesEachArgument(t *testing.T) {
	// Check every case
	for _, c := range cmdlineCases {
		// Report a command line other than the one the program reads back
		if got := supervise.CommandLine(c.args); got != c.want {
			t.Errorf("CommandLine(%q) = %s, want %s", c.args, got, c.want)
		}
	}
}
