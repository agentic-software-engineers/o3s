package vm_test

import (
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// A VM's host key is pinned under the name the VM manager gives the VM.
func TestKeyAliasNamesTheVMAsItsManagerDoes(t *testing.T) {
	tests := map[string]string{"o3s": "lima-o3s", "o3s-" + fixture.HomeName: "lima-o3s-" + fixture.HomeName, "o3s-a_b.c": "lima-o3s-a-b-c"}
	// Name every VM
	for name, want := range tests {
		// Report an alias that differs
		if got := vm.KeyAlias(name); got != want {
			t.Errorf("KeyAlias(%q) = %q, want %q", name, got, want)
		}
	}
}

// The VMs' key and each VM's pinned host key lie below the folder that holds the VMs.
func TestKeyFilesLieWithTheVMs(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	vms := paths.VMs()

	key, known := vm.Key(), vm.KnownHosts("o3s")

	// Require both files below the VMs' folder, the pinned key in the VM's own
	if key != filepath.Join(vms, "_config", "user") || known != filepath.Join(vms, "o3s", "ssh.known_hosts") {
		t.Errorf("Key(), KnownHosts() = %q, %q, want both below %q", key, known, vms)
	}
}
