package vm

import (
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A home kept in the browser names the VM it leaves to a machine at every step that needs it, and reads its VM as
// absent.
func TestTheBrowserLeavesTheVMToAMachine(t *testing.T) {
	b := Native{}

	status, err := b.Status(t.Context(), fixture.VMName)

	// Require the check and the start to name the machine
	if !errors.Is(b.Check(), ErrBrowser) || !errors.Is(b.Start(t.Context(), fixture.VMName), ErrBrowser) {
		t.Errorf("Check() = %v, Start() = %v, want %v", b.Check(), b.Start(t.Context(), fixture.VMName), ErrBrowser)
	}
	// Require the VM read as absent
	if err != nil || status != "Absent" {
		t.Errorf("Status() = %q, %v, want Absent", status, err)
	}
}
