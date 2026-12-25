//go:build !js

package home_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
)

// checkStack runs the cage's stack check on a home with the digest the cage was made with, and hands back what it said.
func checkStack(t *testing.T, dir, digest string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", filepath.Join(dir, ".devcontainer", "cage", "check-stack.sh")) //nolint:gosec // the tests run the script of a home they made
	cmd.Env = append(os.Environ(), "O3S_STACK_DIGEST="+digest)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// aStampedHome hands a test a home whose stack carries its sums and its values for compose, and the digest a cage
// made from them carries.
func aStampedHome(t *testing.T) (string, string) {
	t.Helper()
	// Skip where the tools the cage checks its stack with are out of reach
	for _, tool := range []string{"sha256sum", "sort"} {
		// Skip on the first tool that is missing
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is out of reach", tool)
		}
	}
	dir := anInitializedHome(t)
	digest := home.Digest([]byte(sumsOf(t, dir)), []byte(cageEnv))
	valuesFor(t, dir, cageEnv+"O3S_STACK_DIGEST="+digest+"\n")
	return dir, digest
}

// valuesFor writes the values for compose a home holds.
func valuesFor(t *testing.T, dir, env string) {
	t.Helper()
	// Stop when the values stay unwritten
	if err := os.WriteFile(filepath.Join(dir, ".devcontainer", ".env"), []byte(env), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}

// A cage starts on the stack it was made from.
func TestCheckStackPassesTheStackTheCageWasMadeFrom(t *testing.T) {
	dir, digest := aStampedHome(t)

	out, err := checkStack(t, dir, digest)

	// Require a quiet pass
	if err != nil || out != "" {
		t.Errorf("check-stack.sh = %v\n%s\nwant a quiet pass", err, out)
	}
}

// A cage starts on the values it was made from in another order.
func TestCheckStackPassesTheValuesInAnotherOrder(t *testing.T) {
	dir, digest := aStampedHome(t)
	valuesFor(t, dir, "O3S_STACK_DIGEST="+digest+"\nO3S_MARKER="+fixture.Marker+"\nO3S_CPUS="+strconv.Itoa(fixture.CageCPUs)+"\nO3S_RUNTIME=runc\nO3S_STACK="+fixture.HomeName+"\n")

	out, err := checkStack(t, dir, digest)

	// Require a quiet pass
	if err != nil || out != "" {
		t.Errorf("check-stack.sh = %v\n%s\nwant a quiet pass", err, out)
	}
}

// A cage starts on the stack it was made from after the home gives its config features, env and an install order.
func TestCheckStackPassesTheKeysTheHomeOwns(t *testing.T) {
	dir, digest := aStampedHome(t)
	withTheHomesOwnKeys(t, dir)

	out, err := checkStack(t, dir, digest)

	// Require a quiet pass
	if err != nil || out != "" {
		t.Errorf("check-stack.sh = %v\n%s\nwant a quiet pass", err, out)
	}
}

// A cage stops before it starts on a stack other than the one it was made from, however the stack moved.
func TestCheckStackStopsACageOnAnotherStack(t *testing.T) {
	tests := []struct {
		name       string
		edit       string
		remove     string
		restamp    bool
		values     string
		digestless bool
	}{
		{name: "a file edited since the last stamp", edit: "proxy.env"},
		{name: "a stamp of another stack", edit: "trust.env", restamp: true},
		{name: "a file of the stack gone", remove: "proxy.env"},
		{name: "another runtime", values: strings.Replace(cageEnv, "O3S_RUNTIME=runc", "O3S_RUNTIME=sysbox-runc", 1)},
		{name: "a cage made before stacks carried a digest", digestless: true},
	}
	// Check every way a stack moves
	for _, tt := range tests {
		dir, digest := aStampedHome(t)
		// Move the stack by an edit
		if tt.edit != "" {
			edited(t, dir, tt.edit)
		}
		// Move the stack by a removal
		if tt.remove != "" {
			_ = os.Remove(filepath.Join(dir, ".devcontainer", tt.remove))
		}
		// Stamp the moved stack, as a later start does
		if tt.restamp {
			_, _ = home.Stamp(dir)
		}
		// Move the values a cage takes at create time
		if tt.values != "" {
			valuesFor(t, dir, tt.values+"O3S_STACK_DIGEST="+home.Digest([]byte(sumsOf(t, dir)), []byte(tt.values))+"\n")
		}
		// Make the cage without a digest
		if tt.digestless {
			digest = ""
		}

		out, err := checkStack(t, dir, digest)

		// Require a failure that names the rebuild alone
		if want := "[o3s] ERROR: the stack changed since this cage was made, rebuild the cage\n"; err == nil || out != want {
			t.Errorf("%s: check-stack.sh = %v\n%s\nwant a failure that prints %q alone", tt.name, err, out, want)
		}
	}
}
