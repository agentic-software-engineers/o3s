package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/size"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// errExit carries the exit code of a command o3s handed on to, in the VM or as a new binary, that failed, so o3s fails
// with it too.
type errExit struct{ code int }

// Error names the exit code the command failed with.
func (e errExit) Error() string {
	return fmt.Sprintf("the command exited with %d", e.code)
}

// machine is the VM of a home: the driver that runs it, the home's record, and the VM's name.
type machine struct {
	d    vm.Driver
	r    homes.Record
	name string
}

// homeMachine finds the VM of the home a command works on, and reports whether a driver runs the home's VM.
func homeMachine() (machine, bool, error) {
	r, err := currentHome()
	// Report a home that stays unknown, or one whose stack runs on this machine, as one without a VM
	if err != nil || !r.Driven() {
		return machine{}, false, nil
	}
	m, err := managed(r)
	return m, true, err
}

// managed builds the machine of a home's VM, run by the driver its record names.
func managed(r homes.Record) (machine, error) {
	d, err := driverOf(r)
	// Hand back an engine whose driver this system lacks
	if err != nil {
		return machine{}, err
	}
	return machine{d: d, r: r, name: r.VM()}, nil
}

// state reads where the machine's VM stands.
func (m machine) state(ctx context.Context) (vmstate.State, error) {
	return vm.ReadState(ctx, m.d, m.name, m.r.Name)
}

// failure names why a step of the machine's VM failed, with the VM's serial console as its log.
func (m machine) failure(step string, err error) error {
	return vmFailure(step+" "+m.name, err, vm.SerialLog(m.name))
}

// make creates the machine's VM at the default share of this machine, or gives a VM that stands those sizes for its
// next start.
func (m machine) make(ctx context.Context) error {
	sized, err := size.VM(size.Host(), size.Settings{})
	// Hand back a machine whose share stays unknown
	if err != nil {
		return err
	}
	vmm := vm.Machine{Name: m.name, CPUs: sized.CPUs, Memory: sized.Memory, Disk: size.VMDisk}
	// Hand back a VM that fails to appear, in the driver's words
	if err := m.d.Create(ctx, vmm); err != nil {
		return m.failure("make the VM", err)
	}
	return nil
}

// boot starts the machine's VM where it stays down, naming the start.
func (m machine) boot(cmd *cobra.Command) error {
	status, err := m.d.Status(cmd.Context(), m.name)
	// Hand back a VM whose state stays unknown
	if err != nil {
		return err
	}
	// Leave a running VM as it runs
	if strings.EqualFold(status, string(vmstate.Running)) {
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Starting the VM %s\n", m.name)
	// Hand back a VM that fails to come up, in the driver's words
	if err := m.d.Start(cmd.Context(), m.name); err != nil {
		return m.failure("start the VM", err)
	}
	return nil
}

// push has the home's host process hand the home's files to the o3s in the machine's VM, so the host process stays the
// one that pushes into the VM.
func (m machine) push(ctx context.Context) error {
	p, err := placeOf(m.r)
	// Hand back a host process whose place stays unknown
	if err != nil {
		return err
	}
	return hostd.Push(ctx, p.Control())
}

// guest is the command line that runs the o3s in the machine's VM on the home it holds.
func (m machine) guest(args ...string) []string {
	return append([]string{vm.GuestO3S, "--home", m.r.Name}, args...)
}
