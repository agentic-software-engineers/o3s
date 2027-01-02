package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/config"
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

// sized settles the machine's VM at the size the home sets in its settings, each the default share of this machine
// where the home leaves it out.
func (m machine) sized() (vm.Machine, error) {
	c, err := config.Load(m.r.Path)
	// Hand back a home whose settings fail to load
	if err != nil {
		return vm.Machine{}, err
	}
	set, err := c.VMSettings()
	// Hand back a VM size in another shape
	if err != nil {
		return vm.Machine{}, err
	}
	cage, err := c.CageSettings()
	// Hand back resources in another shape
	if err != nil {
		return vm.Machine{}, err
	}
	sized, err := size.VM(size.Host(), set, cage)
	// Hand back a size beyond this machine, in the settings' words
	if err != nil {
		return vm.Machine{}, fmt.Errorf("size the VM %s: %w", m.name, err)
	}
	return vm.Machine{Name: m.name, CPUs: sized.CPUs, Memory: sized.Memory, Disk: size.VMDisk}, nil
}

// boot starts the machine's VM where it stays down at the size the home sets, naming the start and the size. It makes
// an absent VM, and gives a stopped one that size, keeping its system disk and the data disk with the home's projects.
func (m machine) boot(cmd *cobra.Command) error {
	ctx := cmd.Context()
	status, err := m.d.Status(ctx, m.name)
	// Hand back a VM whose state stays unknown
	if err != nil {
		return err
	}
	// Leave a running VM as it runs, at the size it started with
	if strings.EqualFold(status, string(vmstate.Running)) {
		return nil
	}
	sized, err := m.sized()
	// Hand back a size that stays unsettled
	if err != nil {
		return err
	}
	// Hand back a VM that fails to appear or to take its size, in the driver's words
	if err := m.d.Create(ctx, sized); err != nil {
		return m.failure("make the VM", err)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Starting the VM %s with %d processors and %s\n", m.name, sized.CPUs, size.FormatMemory(sized.Memory))
	err = m.d.Start(ctx, m.name)
	// Carry on with a VM that runs its earlier image again, naming the new image's failure
	if errors.Is(err, vm.ErrRolledBack) && m.running(ctx) {
		warn(cmd.ErrOrStderr(), "%v, its console in %s", err, vm.SerialLog(m.name))
		return nil
	}
	// Hand back a VM that fails to come up, in the driver's words
	if err != nil {
		return m.failure("start the VM", err)
	}
	return nil
}

// running reports whether the machine's VM runs.
func (m machine) running(ctx context.Context) bool {
	status, err := m.d.Status(ctx, m.name)
	return err == nil && strings.EqualFold(status, string(vmstate.Running))
}

// push has the home's host process hand the home's files to the o3s in the machine's VM, so the host process stays the
// one that pushes into the VM.
func (m machine) push(ctx context.Context) error {
	return hostd.Push(ctx, hostd.Locate(m.r.Name, m.r.Path).Control())
}

// guest is the command line that runs the o3s in the machine's VM on the home it holds.
func (m machine) guest(args ...string) []string {
	return append([]string{vm.GuestO3S, "--home", m.r.Name}, args...)
}
