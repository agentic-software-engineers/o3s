package vm

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A VM's compute system boots from its disk over UEFI with the machine's processors and memory, its seed beside the
// disk, its data disk on a controller of its own the guest finds it by, its console on a pipe, Hyper-V sockets open to
// the system and its user alone, the shutdown, heartbeat and time sync services, and no network adapter.
func TestComputeSystemBootsWithHyperVSocketsAlone(t *testing.T) {
	c := computeConfig{
		Machine: Machine{Name: fixture.VMName, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData},
		Folder:  fixture.VMFolder,
		ID:      systemID(fixture.VMName, fixture.VMFolder),
		User:    fixture.UserSID,
	}

	doc, err := computeSystem(c)

	// Require the document the golden file holds
	if err != nil {
		t.Fatalf("computeSystem() = %v", err)
	}
	golden.RequireEqual(t, doc)
}

// A VM's compute system ID starts with the VM's name and tells apart the VMs of the same name in other folders, as
// another user's are.
func TestSystemIDTellsTheVMsFoldersApart(t *testing.T) {
	mine, again := systemID(fixture.VMName, fixture.VMFolder), systemID(fixture.VMName, fixture.VMFolder)
	theirs, other := systemID(fixture.VMName, fixture.OtherVMFolder), systemID(fixture.OtherVMName, fixture.OtherVMFolder)

	// Require one ID per folder, each after the VM's name
	if mine != again || mine == theirs || !strings.HasPrefix(mine, fixture.VMName+"-") || !strings.HasPrefix(other, fixture.OtherVMName+"-") {
		t.Errorf("systemID() = %q, again %q, in another folder %q, of another VM %q, want one ID per folder after the name", mine, again, theirs, other)
	}
}
