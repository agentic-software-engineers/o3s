//go:build e2e

package process_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// hostKey is the public half of the cage's SSH host key, which the host pins.
const hostKey = "/etc/ssh/o3s/ssh_host_ed25519_key"

// A cage holds its SSH host key in a folder root alone reads, and a recreated cage shows the same key, so the host's
// pin on it holds.
func TestARecreatedCageShowsTheSameSSHHostKey(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	before, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "cat", hostKey+".pub")
	// Stop when the cage lacks its host key
	if err != nil || !strings.HasPrefix(before, "ssh-ed25519 ") {
		t.Fatalf("Setup: the cage's host key = %q, %v, want an ed25519 key", before, err)
	}
	modes, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "stat", "-c", "%a %U", "/etc/ssh/o3s", hostKey)
	// Require the folder and the key root's alone
	if err != nil || strings.Join(strings.Fields(modes), " ") != "700 root 600 root" {
		t.Errorf("the host key's folder and key = %q, %v, want both root's alone", modes, err)
	}
	// Require the cage's user kept from the key
	if out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "ubuntu", "cat", hostKey); err == nil {
		t.Errorf("the cage's user read the host key, want it refused\n%s", out)
	}
	// Stop when the cage stays in place
	if out, err := exec.CommandContext(t.Context(), "docker", "rm", "--force", raised.ContainerID).CombinedOutput(); err != nil {
		t.Fatalf("Setup: remove the cage = %v\n%s", err, out)
	}

	again, err := stacktest.DevcontainerUp(t)

	// Stop when the stack fails to come up again
	if err != nil {
		t.Fatalf("DevcontainerUp() again = %v", err)
	}
	after, err := stacktest.ContainerExecAs(t, again.ContainerID, "root", "cat", hostKey+".pub")
	// Require the key the cage showed before
	if err != nil || after != before {
		t.Errorf("the recreated cage's host key = %q, %v, want %q", after, err, before)
	}
}
