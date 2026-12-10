package vm_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// The VM's image runs the o3s the host runs inside the VM, and offers the cage its sockets where the cage's values
// name them.
func TestTheImageForwardsFromTheGuestsO3s(t *testing.T) {
	unit, err := os.ReadFile(filepath.Join("..", "..", "images", "vm", "rootfs", "etc", "systemd", "system", "o3s-forward.service"))

	want := "ExecStart=" + vm.GuestO3S + " host forward " + paths.GuestCageSockets + " "
	// Require the forward run by the guest's o3s into the cage's folder
	if err != nil || !strings.Contains(string(unit), "\n"+want) {
		t.Errorf("o3s-forward.service = %v, want a line starting %q:\n%s", err, want, unit)
	}
}
