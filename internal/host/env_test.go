package host

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	stack "github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/size"
)

// aMarkedHome makes a home's stack folder whose owner drew the marker, as every home holds before its stack starts.
func aMarkedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	// Stop when the stack folder fails to appear
	if err := os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the marker stays undrawn
	if err := Mark(home); err != nil {
		t.Fatalf("Setup: Mark() = %v", err)
	}
	return home
}

// The owner of a home's files draws its marker once, and every later mark keeps it.
func TestMarkDrawsTheMarkerOnce(t *testing.T) {
	home := aMarkedHome(t)
	first := Marker(home)

	err := Mark(home)

	// Require a drawn marker, the same on the second mark
	if err != nil || !regexp.MustCompile(`^o3s-[0-9a-f]{64}$`).MatchString(first) || Marker(home) != first {
		t.Errorf("Mark() = %v, marker %q then %q, want one drawn marker kept", err, first, Marker(home))
	}
}

// The values compose reads name the cage's socket folder and keep the marker the home's owner drew.
func TestEnvKeepsTheMarkerAndNamesTheCageSockets(t *testing.T) {
	home := aMarkedHome(t)
	marker := Marker(home)

	_, err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"})

	// Stop when the values stay unwritten
	if err != nil {
		t.Fatalf("Env() = %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))
	// Require the marker the owner drew
	if !strings.Contains(string(data), "O3S_MARKER="+marker+"\n") {
		t.Errorf(".env lacks the marker %q:\n%s", marker, data)
	}
	// Require the cage's socket folder, and the proxy container's values gone
	if want := "O3S_SOCKETS=" + paths.CageSockets(fixture.HomeName) + "\n"; !strings.Contains(string(data), want) || strings.Contains(string(data), "O3S_UID=") || strings.Contains(string(data), "O3S_SECRETS_DIR=") {
		t.Errorf(".env lacks %q or keeps the proxy container's values:\n%s", want, data)
	}
}

// The values compose reads wait for the home's marker, so a home that lacks one is turned away.
func TestEnvTurnsAwayAHomeWithoutItsMarker(t *testing.T) {
	home := t.TempDir()
	// Stop when the stack folder fails to appear
	if err := os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	_, err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"})

	// Require the missing marker named
	if !errors.Is(err, ErrNoMarker) {
		t.Errorf("Env() = %v, want ErrNoMarker", err)
	}
}

// A home's marker reads back as the one its env file holds, and empty for a home that lacks one.
func TestMarkerReadsTheMarkerTheHomeHolds(t *testing.T) {
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750)
	before := Marker(home)
	// Stop when the env file stays unwritten
	if err := Mark(home); err != nil {
		t.Fatalf("Setup: Mark() = %v", err)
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
		home := aMarkedHome(t)

		_, err := Env(homes.Record{Name: fixture.HomeName, Path: home}, tt.cage)

		data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))
		// Require every value the cage asks for
		for _, want := range tt.want {
			// Report a value the file lacks
			if err != nil || !strings.Contains(string(data), want) {
				t.Errorf("%s: Env() = %v, lacks %q:\n%s", tt.name, err, want, data)
			}
		}
	}
}

// The values compose reads name the proxy's CA folder and the cage's socket folder.
func TestEnvNamesTheFoldersComposeMounts(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", "")
	home := aMarkedHome(t)

	_, err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"})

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
	home := aMarkedHome(t)

	_, err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"})

	data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))
	// Require the stack named after the home
	if want := "O3S_STACK=o3s-" + fixture.HomeName + "\n"; err != nil || !strings.Contains(string(data), want) {
		t.Errorf("Env() = %v, .env lacks %q:\n%s", err, want, data)
	}
}

// The values compose reads carry the digest of the stack a cage made now comes from, over the stack's sums and those
// values, the one it hands back.
func TestEnvNamesTheStackDigest(t *testing.T) {
	home := aMarkedHome(t)
	sums := []byte(fixture.StackDigest + "  compose.yaml\n")

	got, err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", Sums: sums})

	data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))
	want := stack.Digest(sums, data)
	// Require the digest of the sums and the values, written and handed back
	if err != nil || got != want || !strings.Contains(string(data), "\nO3S_STACK_DIGEST="+want+"\n") {
		t.Errorf("Env() = %q, %v, want %q in .env:\n%s", got, err, want, data)
	}
}

// The values compose reads carry the cage's limits, each one written, zero where the cage runs free of it.
func TestEnvNamesTheCageLimits(t *testing.T) {
	memory, _ := size.ParseMemory(fixture.CageMemory)
	// Write the values for every set of limits
	for _, tc := range []struct {
		limits size.Limits
		want   string
	}{
		{size.Limits{CPUs: fixture.CageCPUs, Memory: memory, Pids: size.Pids}, fmt.Sprintf("O3S_CPUS=%d\nO3S_MEMORY=%d\nO3S_PIDS=%d\n", fixture.CageCPUs, memory, size.Pids)},
		{size.Limits{Pids: size.Pids}, fmt.Sprintf("O3S_CPUS=0\nO3S_MEMORY=0\nO3S_PIDS=%d\n", size.Pids)},
		{size.Limits{}, "O3S_CPUS=0\nO3S_MEMORY=0\nO3S_PIDS=0\n"},
	} {
		home := aMarkedHome(t)

		_, err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", Limits: tc.limits})

		data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))
		// Require the limits among the values
		if err != nil || !strings.Contains(string(data), tc.want) {
			t.Errorf("Env(%+v) = %v, .env =\n%s\nwant it to hold %q", tc.limits, err, data, tc.want)
		}
	}
}

// A home whose files arrive from their owner keeps the marker the owner drew.
func TestKeepTakesTheOwnersMarker(t *testing.T) {
	home := t.TempDir()

	err := Keep(home, fixture.Marker)

	// Require the owner's marker
	if got := Marker(home); err != nil || got != fixture.Marker {
		t.Errorf("Keep() = %v, Marker() = %q, want %q", err, got, fixture.Marker)
	}
}

// A home that holds the owner's marker keeps the values written beside it.
func TestKeepLeavesTheValuesBesideTheSameMarker(t *testing.T) {
	home := aMarkedHome(t)
	// Stop when the values stay unwritten
	if _, err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc"}); err != nil {
		t.Fatalf("Setup: Env() = %v", err)
	}
	before, _ := os.ReadFile(filepath.Join(home, EnvName))

	err := Keep(home, Marker(home))

	after, _ := os.ReadFile(filepath.Join(home, EnvName))
	// Require the file as it was
	if err != nil || string(after) != string(before) {
		t.Errorf("Keep() = %v, .env changed:\n%s\nwant:\n%s", err, after, before)
	}
}

// The values compose reads in a home's VM name the folder where the VM's forward offers the cage its sockets.
func TestEnvNamesTheForwardsSocketsInTheVM(t *testing.T) {
	home := aMarkedHome(t)

	_, err := Env(homes.Record{Name: fixture.HomeName, Path: home, Guest: true}, Cage{Runtime: "runc"})

	data, _ := os.ReadFile(filepath.Join(home, EnvName))
	// Require the forward's folder
	if want := "O3S_SOCKETS=" + paths.GuestCageSockets + "\n"; err != nil || !strings.Contains(string(data), want) {
		t.Errorf("Env() = %v, .env lacks %q:\n%s", err, want, data)
	}
}

// A home's stack digest reads back as the one its values were last written with.
func TestDigestReadsTheDigestTheValuesHold(t *testing.T) {
	home := aMarkedHome(t)
	written, err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"})
	// Stop when the values stay unwritten
	if err != nil {
		t.Fatalf("Setup: Env() = %v", err)
	}

	got := Digest(home)

	// Require the digest the values hold
	if got != written {
		t.Errorf("Digest() = %q, want %q", got, written)
	}
}
