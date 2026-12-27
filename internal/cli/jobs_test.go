//go:build linux || darwin || windows

package cli

import (
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// A home whose VM a driver runs runs its jobs on the VM's Docker, through the driver that runs the VM.
func TestJobsOfAHomeInItsVMRunOnTheVMsDocker(t *testing.T) {
	r := homes.VMHome(fixture.HomeName, vm.Native{}.Engine())

	got, err := jobsOn(r)

	want := job.VM{Machine: vm.Native{}, Name: r.VM()}
	// Require the VM's Docker through the native driver
	if err != nil || got != want {
		t.Errorf("jobsOn() = %#v, %v, want %#v", got, err, want)
	}
}

// A home whose VM runs on an engine this system lacks the driver of names the engine.
func TestJobsOfAHomeWithoutItsDriverNameTheEngine(t *testing.T) {
	// Try every engine apart from the system's own
	for _, engine := range []string{homes.CloudHypervisor, homes.HCS, homes.VZ} {
		// Leave out the system's own engine
		if engine == (vm.Native{}).Engine() {
			continue
		}
		_, err := jobsOn(homes.VMHome(fixture.HomeName, engine))

		// Report an engine reached without its driver
		if !errors.Is(err, errNoDriver) {
			t.Errorf("jobsOn(%s) = %v, want %v", engine, err, errNoDriver)
		}
	}
}
