package home_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
)

// A folder counts as a home once it holds the settings or the stack.
func TestExistsKnowsAHome(t *testing.T) {
	empty := t.TempDir()
	written := anInitializedHome(t)

	got := []bool{home.Exists(empty), home.Exists(written)}

	// Require the empty folder apart from the home
	if diff := cmp.Diff([]bool{false, true}, got); diff != "" {
		t.Errorf("Exists() (-want +got):\n%s", diff)
	}
}

// A home that lost its settings or lacks its workspace gets them, and a whole home stays as it is.
func TestSeedWritesWhatTheHomeLacks(t *testing.T) {
	dir := anInitializedHome(t)
	// Stop when the settings stay in place
	if err := os.Remove(filepath.Join(dir, "o3s.json")); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	seeded, err := home.Seed(dir)
	// Stop when the seeding fails
	if err != nil {
		t.Fatalf("Seed() = %v", err)
	}
	again, err := home.Seed(dir)

	// Stop when the second seeding fails
	if err != nil {
		t.Fatalf("Seed() again = %v", err)
	}
	want := []string{filepath.Join(dir, "o3s.json"), filepath.Join(dir, filepath.Base(dir)+".code-workspace")}
	// Require both files seeded once
	if diff := cmp.Diff(want, seeded); diff != "" {
		t.Errorf("Seed() (-want +got):\n%s", diff)
	}
	// Require a whole home left as it is
	if len(again) != 0 {
		t.Errorf("Seed() again = %v, want nothing", again)
	}
}

// A release binary writes its own path as the start hook, so the editor finds it whatever its PATH holds.
func TestInitWritesTheBinaryAsTheStartHook(t *testing.T) {
	tests := []struct {
		version, executable, want string
	}{
		{fixture.Version, "/home/ubuntu/.local/bin/o3s", `"initializeCommand": ["/home/ubuntu/.local/bin/o3s", "init"]`},
		{fixture.Candidate, "/home/ubuntu/.local/bin/o3s-rc", `"initializeCommand": ["/home/ubuntu/.local/bin/o3s-rc", "init"]`},
		{"dev", "/tmp/go-build/o3s", `"initializeCommand": "o3s init"`},
	}
	// Check every kind of build
	for _, tt := range tests {
		home.Version, home.Executable = tt.version, tt.executable
		t.Cleanup(func() { home.Version, home.Executable = "dev", "" })
		dir := anInitializedHome(t)

		data, err := os.ReadFile(filepath.Join(dir, ".devcontainer", "devcontainer.json"))

		// Report a start hook that differs
		if err != nil || !strings.Contains(string(data), tt.want) {
			t.Errorf("version %s: config lacks %s (%v)", tt.version, tt.want, err)
		}
	}
}

// A release binary leaves the start hook of a home in its VM to the o3s the VM holds, and brings that hook to a home
// whose config names the binary of this machine.
func TestAHomeInItsVMStartsThroughTheVMsO3s(t *testing.T) {
	home.Version, home.Executable = fixture.Version, "/home/ubuntu/.local/bin/o3s"
	t.Cleanup(func() { home.Version, home.Executable = "dev", "" })
	dir := anInitializedHome(t)

	changes, err := home.Refresh(dir, true)

	// Stop when the config fails to refresh
	if err := errors.Join(err, home.Write(dir, changes)); err != nil {
		t.Fatalf("Refresh() = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".devcontainer", "devcontainer.json"))
	// Require the config alone to change, to the plain command the VM's PATH answers
	if want := `"initializeCommand": "o3s init"`; err != nil || len(changes) != 1 || !strings.Contains(string(data), want) {
		t.Errorf("Refresh() = %v, config lacks %s (%v)", paths(changes), want, err)
	}
}
