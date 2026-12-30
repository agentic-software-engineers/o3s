//go:build integration && linux

package vm_test

import (
	"os"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// A running VM serves its host: it runs the host's jobs, tells the host of a kill for want of memory and takes the
// home's files, all in one VM, since each leaves the VM running as it found it.
func TestARunningVMServesItsHost(t *testing.T) {
	// Skip a run that leaves the base image unnamed
	if os.Getenv("O3S_VM_IMAGE") == "" {
		t.Skip("set O3S_VM_IMAGE to a packed base image to run the VM")
	}
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	t.Setenv("XDG_STATE_HOME", "")
	o3s := anO3s(t)
	name := fixture.VMName
	d := aVM(t, vm.CloudHypervisor{Proxy: o3s}, name)
	// Stop when the VM fails to be created
	if err := d.Create(t.Context(), vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	started(t, d)
	withThisO3s(t, d, name, o3s)

	t.Run("a host job runs on the VM's Docker", func(t *testing.T) { hostJobRunsOnTheVMsDocker(t, d, name) })
	t.Run("the host learns of a guest OOM kill", func(t *testing.T) { hostLearnsOfAGuestOOMKill(t, d, name) })
	t.Run("a home's files reach the VM", func(t *testing.T) { homesFilesReachTheVM(t, d, name) })
}
