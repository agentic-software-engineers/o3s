// Package supervise runs a home's host process as a service of the user's own, which the system starts at login and
// again whenever the process fails, all within the user's own rights.
package supervise

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// ErrUnavailable reports a user's service manager out of reach, along with the one step that brings it up.
var ErrUnavailable = errors.New("the host process runs under the user's service manager, which is out of reach")

// ErrUnsupported reports a system whose host process arrives with its VM driver, outside the systems o3s supervises on.
var ErrUnsupported = errors.New("o3s runs the host process on Linux and macOS, and on this system with its VM driver")

// Service is a home's host process as the service manager runs it.
type Service struct {
	// Name is the home's name, which names the service.
	Name string
	// Binary is the o3s binary the service runs.
	Binary string
	// Env holds the variables that place the home's files, each as KEY=VALUE in the order of their names.
	Env []string
	// Output is the file that takes the process's own output.
	Output string
}

// Args are the arguments the service runs the binary with.
func (s Service) Args() []string {
	return []string{"--home", s.Name, "host", "serve"}
}

// Manager registers a home's service with the user's service manager and starts it there.
type Manager interface {
	// Install registers the service to start at login and again after a failure, in place of an earlier definition.
	Install(ctx context.Context) error
	// Start asks the manager to run the service.
	Start(ctx context.Context) error
	// Uninstall stops the service and removes it from the manager.
	Uninstall(ctx context.Context) error
}

// Runner runs a command of the service manager and hands back what it printed.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Run runs the manager's command on this system.
func Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	// Name the command and what it printed along with its failure
	if err != nil {
		return out, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return out, nil
}

// unavailable reports the manager out of reach, with the step that brings it up and the reason the manager gave.
func unavailable(step string, err error) error {
	return fmt.Errorf("%w: %s: %w", ErrUnavailable, step, err)
}

// current reports whether the file holds the definition already.
func current(path string, definition []byte) bool {
	held, err := os.ReadFile(path)
	return err == nil && bytes.Equal(held, definition)
}

// write keeps the definition at the path, open to its owner alone, making its folder where it is missing.
func write(path string, definition []byte) error {
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, definition, 0o600)
}

// remove deletes the file, where it exists.
func remove(path string) error {
	// Take a file that is gone already as removed
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
