//go:build e2e

package process_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// hostKey is the public half of the cage's SSH host key, which the host pins.
const hostKey = "/etc/ssh/o3s/host/ssh_host_ed25519_key"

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
	modes, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "stat", "-c", "%a %U", "/etc/ssh/o3s/host", hostKey)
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

// o3s cage ide opens the workspace over the SSH entry it writes for the cage, which reaches the cage's sshd through o3s
// with the host key pinned, and hands every session the variables the cage runs with.
func TestCageIDEOpensTheCageOverItsOwnSSHEntry(t *testing.T) {
	// Stop when the stack fails to come up
	if _, err := stacktest.DevcontainerUp(t); err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	bin := t.TempDir()
	opened := filepath.Join(bin, "opened")
	// Stop when the stand-in for the VS Code CLI stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "code"), []byte("#!/bin/sh\necho \"$@\" > "+opened+"\n"), 0o755); err != nil { //nolint:gosec // the test runs its stand-in
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	out, err := stacktest.O3s(t, "cage", "ide")

	// Stop when o3s fails to open the cage
	if err != nil {
		t.Fatalf("o3s cage ide = %v\n%s", err, out)
	}
	args, _ := os.ReadFile(opened)
	_, rest, ok := strings.Cut(string(args), "vscode-remote://ssh-remote+")
	alias, _, _ := strings.Cut(rest, "/")
	// Stop when VS Code opens another address than the cage's SSH entry
	if !ok || !strings.HasSuffix(alias, ".cage") {
		t.Fatalf("code %s, want the workspace over the cage's SSH entry", args)
	}
	session, err := exec.CommandContext(t.Context(), "ssh", "-F", filepath.Join(paths.SSH(), alias+".config"), "-o", "BatchMode=yes",
		alias, `printf '%s %s' "$HTTPS_PROXY" "$SSH_AUTH_SOCK"`).CombinedOutput()

	// Require a session over the pinned entry with the cage's proxy and its own SSH agent
	if err != nil || string(session) != "http://proxy.o3s.internal:3128 /run/o3s/agent.sock" {
		t.Errorf("ssh %s = %q, %v, want the cage's proxy and SSH agent", alias, session, err)
	}
}
