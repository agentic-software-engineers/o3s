//go:build integration

package vm_test

import (
	"context"
	"os"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/internal/vm/vmtest"
)

// The driver takes a VM through its life the way the scripted driver does, so the scripts assert what holds for it.
func TestTheDriverKeepsTheDriverContract(t *testing.T) {
	// Skip a run that leaves the base image unnamed
	if os.Getenv("O3S_VM_IMAGE") == "" {
		t.Skip("set O3S_VM_IMAGE to a packed base image to run the VM")
	}

	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	d := aDriver(t)
	name := fixture.VMName
	t.Cleanup(func() { _ = d.Delete(context.Background(), name) })
	keepingTheVMsLogs(t, name)

	vmtest.DriverContract(t, d, vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData})
}
