//go:build linux || darwin || windows || js

package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/homeview"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/oom"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// Drivers are the drivers that run the homes' VMs on this system, by the engine names the homes' records carry: the
// system's native driver under the engine it names, where a build or a test may set a driver of its own.
var Drivers = map[string]vm.Driver{vm.Native{}.Engine(): vm.Native{}}

// driverOf finds the driver that runs a home's VM, by the engine its record names.
func driverOf(r homes.Record) (vm.Driver, error) {
	d, ok := Drivers[r.Engine]
	// Name an engine whose driver this system lacks
	if !ok {
		return nil, fmt.Errorf("the home %s runs its VM on %s, and %w", r.Name, r.Engine, errNoDriver)
	}
	return d, nil
}

// leftToMachine names why the driver of an engine leaves every home's VM, stack and cage to a machine home, and is nil
// where this system runs them or knows no driver of the engine.
func leftToMachine(engine string) error {
	d, ok := Drivers[engine]
	// Leave a home without a driver to the engine its record names
	if !ok {
		return nil
	}
	err := vm.Check(d)
	// Name a driver that leaves the VM to a machine home, and nothing else
	if errors.Is(err, vm.ErrOnMachine) {
		return err
	}
	return nil
}

// pushInto hands back what pushes a home's files into its VM through the VM's driver, the o3s inside receiving them,
// which the home's host process runs as the one that pushes.
func pushInto(r homes.Record) (func(context.Context) error, error) {
	d, err := driverOf(r)
	// Hand back an engine whose driver this system lacks
	if err != nil {
		return nil, err
	}
	receive := []string{vm.GuestO3S, "home", "receive", r.Name}
	return func(ctx context.Context) error {
		return homeview.Push(ctx, d, r.VM(), receive, r.Path, host.CertFile(paths.Proxy()))
	}, nil
}

// vmPlace settles where the host process of a home whose VM a driver runs keeps its files, the cage reaching it over
// the VM's vsock.
func vmPlace(r homes.Record) (hostd.Place, error) {
	d, err := driverOf(r)
	// Hand back an engine whose driver this system lacks
	if err != nil {
		return hostd.Place{}, err
	}
	return hostd.PlaceInVM(r.Name, d.Vsock(r.VM()))
}

// vmOOM follows the out-of-memory kills inside the VM of a home whose VM a driver runs, through the VM's shell.
func vmOOM(r homes.Record) func(context.Context, func(oom.Kill)) error {
	return func(ctx context.Context, report func(oom.Kill)) error {
		d, err := driverOf(r)
		// Hand back an engine whose driver this system lacks
		if err != nil {
			return err
		}
		vm.FollowOOM(ctx, d, r.VM(), report)
		return nil
	}
}
