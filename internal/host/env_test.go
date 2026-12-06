package host

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/size"
)

// The values compose reads name the cage's socket folder and keep the marker the cage already holds.
func TestEnvKeepsTheMarkerAndNamesTheCageSockets(t *testing.T) {
	home := t.TempDir()
	// Stop when the stack folder fails to appear
	if err := os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the first run fails
	if err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"}); err != nil {
		t.Fatalf("Env() = %v", err)
	}
	first, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))

	err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"})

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
	if want := "O3S_SOCKETS=" + paths.CageSockets(fixture.HomeName) + "\n"; !strings.Contains(string(second), want) || strings.Contains(string(second), "O3S_UID=") || strings.Contains(string(second), "O3S_SECRETS_DIR=") {
		t.Errorf(".env lacks %q or keeps the proxy container's values:\n%s", want, second)
	}
}

// A home's marker reads back as the one its env file holds, and empty for a home that lacks one.
func TestMarkerReadsTheMarkerTheHomeHolds(t *testing.T) {
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750)
	before := Marker(home)
	// Stop when the env file stays unwritten
	if err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"}); err != nil {
		t.Fatalf("Setup: Env() = %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))

	got := Marker(home)

	// Require empty first, then the marker the file holds
	if before != "" || got == "" || !strings.Contains(string(data), "O3S_MARKER="+got+"\n") {
		t.Errorf("Marker before = %q, after = %q, want empty then the file's marker:\n%s", before, got, data)
	}
}

// The values compose reads name the cage's runtime and whether it gains privileges, as the cage asks.
func TestEnvNamesTheRuntimeAndPrivileges(t *testing.T) {
	tests := []struct {
		name string
		cage Cage
		want []string
	}{
		{"a cage under Sysbox", Cage{Runtime: "sysbox-runc", AppArmorProfile: "unconfined", NoNewPrivileges: true},
			[]string{"O3S_RUNTIME=sysbox-runc\n", "O3S_APPARMOR_PROFILE=unconfined\n", "O3S_NO_NEW_PRIVILEGES=true\n"}},
		{"a cage under runc", Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"},
			[]string{"O3S_RUNTIME=runc\n", "O3S_APPARMOR_PROFILE=o3s-cage\n", "O3S_NO_NEW_PRIVILEGES=false\n"}},
	}
	// Write the values for every cage
	for _, tt := range tests {
		home := t.TempDir()
		// Stop when the stack folder fails to appear
		if err := os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750); err != nil {
			t.Fatalf("Setup: %v", err)
		}

		err := Env(homes.Record{Name: fixture.HomeName, Path: home}, tt.cage)

		data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))
		// Require every value the cage asks for
		for _, want := range tt.want {
			if err != nil || !strings.Contains(string(data), want) {
				t.Errorf("%s: Env() = %v, lacks %q:\n%s", tt.name, err, want, data)
			}
		}
	}
}

// The values compose reads name the proxy's CA folder and the cage's socket folder.
func TestEnvNamesTheFoldersComposeMounts(t *testing.T) {
	state, home := t.TempDir(), t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_RUNTIME_DIR", "")
	// Stop when the stack folder fails to appear
	if err := os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"})

	// Stop when the values stay unwritten
	if err != nil {
		t.Fatalf("Env() = %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))
	want := []string{
		"O3S_PROXY_DIR=" + paths.Proxy() + "\n",
		"O3S_SOCKETS=" + paths.CageSockets(fixture.HomeName) + "\n",
	}
	// Require every folder named
	for _, line := range want {
		// Report a folder the file lacks
		if !strings.Contains(string(data), line) {
			t.Errorf(".env lacks %q:\n%s", line, data)
		}
	}
	// Require those two folders to be every folder the file names
	if got := len(regexp.MustCompile(`(?m)^O3S_[A-Z_]+=/`).FindAll(data, -1)); got != len(want) {
		t.Errorf(".env names %d folders, want %d:\n%s", got, len(want), data)
	}
}

// The values compose reads name the stack after the home.
func TestEnvNamesTheStackAfterTheHome(t *testing.T) {
	home := t.TempDir()
	// Stop when the stack folder fails to appear
	if err := os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"})

	data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))
	// Require the stack named after the home
	if want := "O3S_STACK=o3s-" + fixture.HomeName + "\n"; err != nil || !strings.Contains(string(data), want) {
		t.Errorf("Env() = %v, .env lacks %q:\n%s", err, want, data)
	}
}

// The values compose reads carry the cage's processor limit for the machine the stack runs on.
func TestEnvNamesTheCageCPUs(t *testing.T) {
	home := t.TempDir()
	// Stop when the stack folder fails to appear
	if err := os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the values fail to write
	if err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc"}); err != nil {
		t.Fatalf("Env() = %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))
	want := fmt.Sprintf("O3S_CPUS=%d\n", size.CageCPUs(runtime.NumCPU()))
	// Require the limit among the values
	if !strings.Contains(string(data), want) {
		t.Errorf(".env =\n%s\nwant it to hold %q", data, want)
	}
}
