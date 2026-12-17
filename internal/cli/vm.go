package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/size"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// errExit carries the exit code of a command that ran in the VM and failed, so o3s fails with it too.
type errExit struct{ code int }

// Error names the exit code the command in the VM failed with.
func (e errExit) Error() string {
	return fmt.Sprintf("the command in the VM exited with %d", e.code)
}

// machine is the VM of a home: the manager that runs it, writing its own records to the home's VM log, the home's
// name, and the VM's name.
type machine struct {
	lima       vm.Lima
	home, name string
}

// homeMachine finds the VM of the home a command works on, and reports whether the home lives in one.
func homeMachine() (machine, bool, error) {
	r, err := currentHome()
	// Report a home that stays unknown, or one that lives on this machine, as one without a VM
	if err != nil || !r.InVM() {
		return machine{}, false, nil
	}
	m, err := managed(r)
	return m, true, err
}

// managed builds the machine of a home's VM, its manager writing to the home's VM log.
func managed(r homes.Record) (machine, error) {
	lima, err := vm.Manager()
	// Hand back a host that lacks the VM manager
	if err != nil {
		return machine{}, err
	}
	return machine{lima: lima.LoggingTo(vmLog{path: vmLogPath(r.Name)}), home: r.Name, name: r.VM()}, nil
}

// state reads where the machine's VM stands.
func (m machine) state(ctx context.Context) (vmstate.State, error) {
	return vm.ReadState(ctx, m.lima, m.name, m.home)
}

// resources are the processors and memory the home sets for its VM in place of Lima's defaults, none so far, since the
// home's settings live inside the VM.
func (m machine) resources() size.Settings { return size.Settings{} }

// vmLogPath is where the VM manager's records for a home go, in the folder o3s keeps for the home.
func vmLogPath(home string) string {
	return filepath.Join(paths.Home(home), "vm.log")
}

// vmLog appends the VM manager's records to the home's VM log, opening it for each write so the file stays closed
// between writes.
type vmLog struct {
	path string
}

// Write appends records to the log, and drops them where the log fails to open.
func (l vmLog) Write(p []byte) (int, error) {
	// Drop the records where the log's folder fails to appear
	if err := os.MkdirAll(filepath.Dir(l.path), 0o750); err != nil {
		return len(p), nil
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	// Drop the records where the log fails to open
	if err != nil {
		return len(p), nil
	}
	defer f.Close()
	return f.Write(p)
}
