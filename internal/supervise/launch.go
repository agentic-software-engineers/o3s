package supervise

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// RestartPause is how long the launcher waits before it runs a binary again after a failure, as the systemd unit's
// RestartSec does.
const RestartPause = 5 * time.Second

// launcherName is the windowless launcher's file, which a Windows release ships beside the o3s binary.
const launcherName = "o3sw.exe"

// LauncherBeside is the launcher beside a binary, the one every channel's binary in the folder shares.
func LauncherBeside(binary string) string {
	return filepath.Join(filepath.Dir(binary), launcherName)
}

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
	// Pause is how long Keep waits before it runs the binary again after a failure.
	Pause time.Duration
}

// LaunchOf is the launch of a service's host process.
func LaunchOf(s Service) Launch {
	return Launch{Output: s.Output, Env: s.Env, Binary: s.Binary, Args: s.Args(), Pause: RestartPause}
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

// ParseLaunch reads the launch the launcher's arguments carry, which name the output file and the binary.
func ParseLaunch(args []string) (Launch, error) {
	l := Launch{Pause: RestartPause}
	// Read each flag up to the binary
	for i := 0; i < len(args); i += 2 {
		// Take the binary and its arguments after the separator
		if args[i] == "--" {
			// Turn away a separator that names no binary, or a launch without its output file
			if i+1 >= len(args) || l.Output == "" {
				return Launch{}, ErrLaunchArgs
			}
			l.Binary, l.Args = args[i+1], args[i+2:]
			return l, nil
		}
		// Turn away a flag that lacks its value
		if i+1 >= len(args) {
			return Launch{}, ErrLaunchArgs
		}
		// Take the flag's value or turn away an unknown flag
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

// Keep runs the binary until it ends with success, again after each failure a pause apart, as launchd's KeepAlive and
// systemd's Restart=on-failure do. A binary that fails to start counts as a failure, which keeps the launcher through
// an upgrade that replaces the binary. Keep hands back the code of the last run once the context ends.
func (l Launch) Keep(ctx context.Context) (int, error) {
	// Run the binary again while it fails and the context lasts
	for {
		code, err := l.Run(ctx)
		// Hand back a run the context ended
		if ctx.Err() != nil {
			return code, ctx.Err()
		}
		// End with the binary's success
		if err == nil && code == 0 {
			return 0, nil
		}
		// Say why the binary failed to start, since the output file is the launcher's only voice
		if err != nil {
			l.Note(err.Error())
		}
		t := time.NewTimer(l.Pause)
		// Wait out the pause, or stop once the context ends
		select {
		case <-ctx.Done():
			t.Stop()
			return code, ctx.Err()
		case <-t.C:
		}
	}
}

// Note appends a line to the launch's output file under the launcher's name, for what the launcher itself has to
// say, which has no console.
func (l Launch) Note(line string) {
	out, err := os.OpenFile(l.Output, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	// Leave the note unsaid where the file fails to open
	if err != nil {
		return
	}
	defer out.Close()
	_, _ = fmt.Fprintln(out, "o3sw: "+line)
}
