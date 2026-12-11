package cli

import (
	"context"
	"fmt"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/oom"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// drivers are the drivers that run the homes' VMs on this system, by the engine names the homes' records carry.
var drivers = map[string]vm.Driver{homes.CloudHypervisor: vm.CloudHypervisor{}}

// driverOf finds the driver that runs a home's VM, by the engine its record names.
func driverOf(r homes.Record) (vm.Driver, error) {
	d, ok := drivers[r.Engine]
	// Name an engine whose driver this system lacks
	if !ok {
		return nil, fmt.Errorf("the home %s runs its VM on %s, and %w", r.Name, r.Engine, errNoDriver)
	}
	return d, nil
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
