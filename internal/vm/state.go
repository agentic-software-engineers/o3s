package vm

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// State is where a home's VM stands, as every command that shows or takes the VM reads it.
type State string

// The states a home's VM is in.
const (
	// Absent is a home whose VM the manager lacks, gone or yet to be made.
	Absent State = "absent"
	// Unfinished is a VM that o3s init started making and has yet to finish.
	Unfinished State = "unfinished"
	// Stopped is a finished VM at rest.
	Stopped State = "stopped"
	// Running is a finished VM that runs.
	Running State = "running"
)

// readyFile is the file in a home's state folder that marks its VM as finished.
const readyFile = "vm-ready"

// MarkReady records that the VM of a home, by the home's name, holds the finished home, so the VM reads as finished
// from then on.
func MarkReady(home string) error {
	return os.WriteFile(filepath.Join(paths.Home(home), readyFile), nil, 0o600)
}

// ready reports whether the VM of a home, by the home's name, holds the finished home.
func ready(home string) bool {
	_, err := os.Stat(filepath.Join(paths.Home(home), readyFile))
	return !errors.Is(err, fs.ErrNotExist)
}

// Inspector reads the state of a home's VM as its engine names it, such as Running or Stopped, and Absent where the
// home lacks one.
type Inspector interface {
	Status(ctx context.Context, name string) (string, error)
}

// ReadState reads where a home's VM stands, by the VM's name and the home's, from whichever engine runs it.
func ReadState(ctx context.Context, engine Inspector, name, home string) (State, error) {
	status, err := engine.Status(ctx, name)
	// Hand back a VM whose state stays unknown
	if err != nil {
		return "", err
	}
	// Read the state the manager names, a VM o3s init has yet to finish read as unfinished whatever it does
	switch {
	case status == "Absent":
		return Absent, nil
	case !ready(home):
		return Unfinished, nil
	case strings.EqualFold(status, "Running"):
		return Running, nil
	}
	return Stopped, nil
}
