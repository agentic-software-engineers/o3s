package vm_test

import (
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// A VM's SSH host carries the name the VM manager gives it in the config it writes for the VM.
func TestSSHHostNamesTheVMAsItsConfigDoes(t *testing.T) {
	tests := map[string]string{"o3s": "lima-o3s", "o3s-" + fixture.HomeName: "lima-o3s-" + fixture.HomeName, "o3s-a_b.c": "lima-o3s-a-b-c"}
	// Name every VM
	for name, want := range tests {
		// Report a host that differs
		if got := vm.SSHHost(name); got != want {
			t.Errorf("SSHHost(%q) = %q, want %q", name, got, want)
		}
	}
}

// The SSH configs lie in every VM's own folder, below the folder that holds the VMs.
func TestSSHConfigsMatchEveryVMsConfig(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	got := vm.SSHConfigs()

	// Require a pattern that matches a VM's config
	if ok, err := filepath.Match(got, filepath.Join(filepath.Dir(filepath.Dir(got)), "o3s", "ssh.config")); err != nil || !ok {
		t.Errorf("SSHConfigs() = %q, want a pattern over every VM's ssh.config", got)
	}
}
