package supervise

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// ErrLaunchArgs reports launcher arguments that name no binary, or a flag the launcher lacks.
var ErrLaunchArgs = errors.New("the launcher takes --output FILE, --env KEY=VALUE, then -- and the binary with its arguments")

// Launch is how the hidden launcher runs a service's binary on a system whose service manager neither sets variables
// nor keeps output: with the variables set, its output appended to the file, and without a window of its own.
type Launch struct {
	// Output is the file that takes the binary's output.
	Output string
	// Env holds the variables the binary runs with, each as KEY=VALUE.
	Env []string
	// Binary is the program the launcher runs.
	Binary string
	// Args are the arguments the binary runs with.
	Args []string
}

// LaunchOf is the launch of a service's host process.
func LaunchOf(s Service) Launch {
	return Launch{Output: s.Output, Env: s.Env, Binary: s.Binary, Args: s.Args()}
}

// Flags are the launcher's arguments that carry the launch.
func (l Launch) Flags() []string {
	flags := []string{"--output", l.Output}
	// Carry every variable
	for _, kv := range l.Env {
		flags = append(flags, "--env", kv)
	}
	return append(append(flags, "--", l.Binary), l.Args...)
}

// ParseLaunch reads the launch the launcher's arguments carry.
func ParseLaunch(args []string) (Launch, error) {
	var l Launch
	// Read each flag up to the binary
	for i := 0; i < len(args); i += 2 {
		// Take the binary and its arguments after the separator
		if args[i] == "--" {
			// Turn away a separator that names no binary
			if i+1 >= len(args) {
				return Launch{}, ErrLaunchArgs
			}
			l.Binary, l.Args = args[i+1], args[i+2:]
			return l, nil
		}
		// Turn away a flag that lacks its value
		if i+1 >= len(args) {
			return Launch{}, ErrLaunchArgs
		}
		switch flag, value := args[i], args[i+1]; flag {
		case "--output":
			l.Output = value
		case "--env":
			// Turn away a variable without its value
			if !strings.Contains(value, "=") {
				return Launch{}, fmt.Errorf("%w: %s", ErrLaunchArgs, value)
			}
			l.Env = append(l.Env, value)
		default:
			return Launch{}, fmt.Errorf("%w: %s", ErrLaunchArgs, flag)
		}
	}
	return Launch{}, ErrLaunchArgs
}

// Run runs the binary until it ends, with the launch's variables, its output appended to the file and no window of
// its own, and hands back the binary's exit code.
func (l Launch) Run(ctx context.Context) (int, error) {
	out, err := os.OpenFile(l.Output, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	// Hand back an output file that fails to open
	if err != nil {
		return 0, err
	}
	defer out.Close()
	cmd := exec.CommandContext(ctx, l.Binary, l.Args...) //nolint:gosec // the launcher runs the binary its own service names
	cmd.Env = append(os.Environ(), l.Env...)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = windowless()
	err = cmd.Run()
	// Hand back the code of a binary that ran and ended with a failure
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode(), nil
	}
	// Hand back a binary that fails to start
	if err != nil {
		return 0, err
	}
	return 0, nil
}
