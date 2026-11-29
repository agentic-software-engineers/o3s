package host

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// The values compose reads name the cage's socket folder and keep the marker the cage already holds.
func TestEnvKeepsTheMarkerAndNamesTheCageSockets(t *testing.T) {
	home := t.TempDir()
	// Stop when the stack folder fails to appear
	if err := os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the first run fails
	if err := Env(home, "o3s-cage"); err != nil {
		t.Fatalf("Env() = %v", err)
	}
	first, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))

	err := Env(home, "o3s-cage")

	// Stop when the second run fails
	if err != nil {
		t.Fatalf("Env() again = %v", err)
	}
	second, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))
	marker := regexp.MustCompile(`(?m)^O3S_MARKER=o3s-[0-9a-f]{64}$`).Find(first)
	// Require a fresh marker on the first run, kept on the second
	if marker == nil || !strings.Contains(string(second), string(marker)) {
		t.Errorf("markers %q then:\n%s", marker, second)
	}
	// Require the cage's socket folder, and the proxy container's values gone
	if want := "O3S_SOCKETS=" + paths.CageSockets(home) + "\n"; !strings.Contains(string(second), want) || strings.Contains(string(second), "O3S_UID=") || strings.Contains(string(second), "O3S_SECRETS_DIR=") {
		t.Errorf(".env lacks %q or keeps the proxy container's values:\n%s", want, second)
	}
}

// A home's marker reads back as the one its env file holds, and empty for a home that lacks one.
func TestMarkerReadsTheMarkerTheHomeHolds(t *testing.T) {
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750)
	before := Marker(home)
	// Stop when the env file stays unwritten
	if err := Env(home, "o3s-cage"); err != nil {
		t.Fatalf("Setup: Env() = %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))

	got := Marker(home)

	// Require empty first, then the marker the file holds
	if before != "" || got == "" || !strings.Contains(string(data), "O3S_MARKER="+got+"\n") {
		t.Errorf("Marker before = %q, after = %q, want empty then the file's marker:\n%s", before, got, data)
	}
}
