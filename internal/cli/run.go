// Package cli turns a command line into changes to an o3s home.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
	"github.com/agentic-software-engineers/o3s/internal/tui"
)

// ErrUsage marks a command line with missing or malformed arguments.
var ErrUsage = errors.New("usage error")

// Streams are where a command reads its input and writes its output.
type Streams struct {
	In       io.Reader
	Out, Err io.Writer
}

// Run executes a command line and returns 0, 2 for a usage error, the exit code of a command run in the VM, or 1 for any other failure.
func Run(ctx context.Context, args []string, s Streams) int {
	home.Version = version()
	home.Digests = Digests
	home.Executable, _ = executable()
	// Remove the binary and the launcher an earlier update moved aside, where the binary knows its file
	if home.Executable != "" {
		release.Clean(platform, home.Executable)
		release.Clean(platform, supervise.LauncherBeside(home.Executable))
	}
	// Lead a user at a terminal through the menu when the command is left out
	if len(args) == 0 && isInteractive(s.In, s.Out) {
		return runMenu(ctx, s)
	}
	root := newRoot(s)
	root.SetArgs(append([]string{}, args...))
	cmd, err := root.ExecuteContextC(ctx)
	// Report success
	if err == nil {
		return 0
	}
	// Pass on the exit code of a command that ran in the VM and failed, which printed its own failure
	if exit, ok := errors.AsType[errExit](err); ok {
		return exit.code
	}
	say(s.Err, fmt.Sprintf("error: %v", err))
	// Leave the error where the menu asks for it, which outlasts the terminal it printed on
	if file := os.Getenv(tui.ErrorFileEnv); file != "" {
		_ = os.WriteFile(file, fmt.Appendf(nil, "error: %v\n", err), 0o600) //nolint:gosec // the menu names a file it made for this run alone
	}
	// Point a usage error at the help of the command it hit
	if isUsage(err) {
		fmt.Fprintf(s.Err, "Run '%s --help' for usage.\n", cmd.CommandPath())
		return 2
	}
	return 1
}

// isUsage reports whether an error comes from the command line.
func isUsage(err error) bool {
	// Read a broken settings file as a failure of the home, whatever rule it breaks
	if errors.Is(err, config.ErrMalformed) {
		return false
	}
	return errors.Is(err, ErrUsage) || errors.Is(err, config.ErrInvalid) || errors.Is(err, secrets.ErrInvalid) || errors.Is(err, registry.ErrInvalid)
}

// warn names something the user should know on stderr, so it stays apart from a command's output.
func warn(w io.Writer, format string, args ...any) {
	say(w, fmt.Sprintf("warning: "+format, args...))
}
