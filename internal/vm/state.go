package vm

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// readyFile is the file in a home's state folder that marks its VM as finished.
const readyFile = "vm-ready"

// MarkReady records that the VM of a home, by the home's name, holds the finished home, so the VM reads as finished
// from then on.
func MarkReady(home string) error {
	return os.WriteFile(filepath.Join(paths.Home(home), readyFile), nil, 0o600)
}

// MarkUnfinished records that the VM of a home, by the home's name, has yet to hold the finished home, so a VM made
// again reads as unfinished until its init ends.
func MarkUnfinished(home string) error {
	err := os.Remove(filepath.Join(paths.Home(home), readyFile))
	// Take a VM unmarked already as unfinished
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// ready reports whether the VM of a home, by the home's name, holds the finished home.
func ready(home string) bool {
	_, err := os.Stat(filepath.Join(paths.Home(home), readyFile))
	return !errors.Is(err, fs.ErrNotExist)
}

// The states an engine names a VM in.
const (
	// StatusAbsent is a VM the engine lacks, gone or yet to be made.
	StatusAbsent = "Absent"
	// StatusRunning is a VM the engine runs.
	StatusRunning = "Running"
	// StatusStopped is a VM the engine keeps at rest.
	StatusStopped = "Stopped"
)

// Inspector reads the state of a home's VM as its engine names it, such as Running or Stopped, and Absent where the
// home lacks one.
type Inspector interface {
	Status(ctx context.Context, name string) (string, error)
}

// ReadState reads where a home's VM stands, by the VM's name and the home's, from whichever engine runs it.
func ReadState(ctx context.Context, engine Inspector, name, home string) (vmstate.State, error) {
	status, err := engine.Status(ctx, name)
	// Hand back a VM whose state stays unknown
	if err != nil {
		return "", err
	}
	// Read the state the engine names, a VM o3s init has yet to finish read as unfinished whatever it does
	switch {
	case status == StatusAbsent:
		return vmstate.Absent, nil
	case !ready(home):
		return vmstate.Unfinished, nil
	case strings.EqualFold(status, StatusRunning):
		return vmstate.Running, nil
	}
	return vmstate.Stopped, nil
}
