package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/size"
)

// aDaemon puts a fake docker on PATH that answers info with the security options given, or fails.
func aDaemon(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	// Stop when the fake stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil { //nolint:gosec // the test runs its fake
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("PATH", bin)
}

// The daemon's own security options say whether it confines containers with AppArmor.
func TestDaemonAppArmorAsksDocker(t *testing.T) {
	tests := []struct {
		name, options string
		want          bool
	}{
		{"a daemon with AppArmor", `["name=apparmor","name=seccomp,profile=builtin","name=cgroupns"]`, true},
		{"a daemon with runc alone", `["name=seccomp,profile=builtin","name=cgroupns"]`, false},
	}
	// Ask every daemon
	for _, tt := range tests {
		aDaemon(t, "echo '"+tt.options+"'")

		got, err := DaemonAppArmor(t.Context())

		// Report an answer that differs
		if err != nil || got != tt.want {
			t.Errorf("%s: DaemonAppArmor() = %v, %v, want %v", tt.name, got, err, tt.want)
		}
	}
}

// A daemon out of reach is an error that names Docker.
func TestDaemonAppArmorNamesADaemonOutOfReach(t *testing.T) {
	aDaemon(t, "echo 'Cannot connect to the Docker daemon' >&2; exit 1")

	_, err := DaemonAppArmor(t.Context())

	// Require an error that names Docker
	if err == nil || !strings.Contains(err.Error(), "Docker") {
		t.Errorf("DaemonAppArmor() = %v, want an error naming Docker", err)
	}
}

// The values compose reads name the cage's AppArmor profile, or unconfined where the home opts out.
func TestEnvNamesTheProfile(t *testing.T) {
	// Write the values for each profile
	for _, profile := range []string{"o3s-cage", "unconfined"} {
		home := t.TempDir()
		// Stop when the stack folder fails to appear
		if err := os.MkdirAll(filepath.Join(home, ".devcontainer"), 0o750); err != nil {
			t.Fatalf("Setup: %v", err)
		}

		err := Env(homes.Record{Name: fixture.HomeName, Path: home}, Cage{Runtime: "runc", AppArmorProfile: profile})

		data, _ := os.ReadFile(filepath.Join(home, ".devcontainer", ".env"))
		// Require the profile among the values
		if err != nil || !strings.Contains(string(data), "O3S_APPARMOR_PROFILE="+profile+"\n") {
			t.Errorf("Env(%s) = %v:\n%s", profile, err, data)
		}
	}
}

// The daemon's runtimes say whether it offers Sysbox.
func TestDaemonSysboxAsksDocker(t *testing.T) {
	tests := []struct {
		name, runtimes string
		want           bool
	}{
		{"a daemon with Sysbox", `{"io.containerd.runc.v2":{"path":"runc"},"runc":{"path":"runc"},"sysbox-runc":{"path":"/usr/bin/sysbox-runc"}}`, true},
		{"a daemon with runc alone", `{"io.containerd.runc.v2":{"path":"runc"},"runc":{"path":"runc"}}`, false},
	}
	// Ask every daemon
	for _, tt := range tests {
		aDaemon(t, "echo '"+tt.runtimes+"'")

		got, err := DaemonSysbox(t.Context())

		// Report an answer that differs
		if err != nil || got != tt.want {
			t.Errorf("%s: DaemonSysbox() = %v, %v, want %v", tt.name, got, err, tt.want)
		}
	}
}

// A daemon out of reach is an error that names Docker.
func TestDaemonSysboxNamesADaemonOutOfReach(t *testing.T) {
	aDaemon(t, "echo 'Cannot connect to the Docker daemon' >&2; exit 1")

	_, err := DaemonSysbox(t.Context())

	// Require an error that names Docker
	if err == nil || !strings.Contains(err.Error(), "Docker") {
		t.Errorf("DaemonSysbox() = %v, want an error naming Docker", err)
	}
}

// The daemon's own info says which of the cage's limits it enforces.
func TestDaemonLimitsAsksDocker(t *testing.T) {
	tests := []struct {
		name, info string
		want       Enforced
	}{
		{"a daemon with every controller", `{"cpus":true,"memory":true,"pids":true}`, Enforced{CPUs: true, Memory: true, Pids: true}},
		{"a daemon free of cgroup controllers", `{"cpus":false,"memory":false,"pids":false}`, Enforced{}},
	}
	// Ask every daemon
	for _, tt := range tests {
		aDaemon(t, "echo '"+tt.info+"'")

		got, err := DaemonLimits(t.Context())

		// Report an answer that differs
		if err != nil || got != tt.want {
			t.Errorf("%s: DaemonLimits() = %+v, %v, want %+v", tt.name, got, err, tt.want)
		}
	}
}

// A daemon out of reach is an error that names Docker.
func TestDaemonLimitsNamesADaemonOutOfReach(t *testing.T) {
	aDaemon(t, "echo 'Cannot connect to the Docker daemon' >&2; exit 1")

	_, err := DaemonLimits(t.Context())

	// Require an error that names Docker
	if err == nil || !strings.Contains(err.Error(), "Docker") {
		t.Errorf("DaemonLimits() = %v, want an error naming Docker", err)
	}
}

// Each limit the daemon leaves unenforced reads as zero, which compose leaves unset, and the ones the cage asks for go by
// their names.
func TestEnforcedLeavesOutWhatTheDaemonDrops(t *testing.T) {
	limits := size.Limits{CPUs: fixture.CageCPUs, Memory: fixture.VMMemory, Pids: size.Pids}

	got, unenforced := Enforced{Memory: true}.Apply(limits)

	want := size.Limits{Memory: fixture.VMMemory}
	// Require the enforced limit alone, and the others named
	if got != want || !cmp.Equal(unenforced, []string{"cpus", "pids"}) {
		t.Errorf("Apply() = %+v, %v, want %+v and cpus, pids", got, unenforced, want)
	}
}

// A limit the cage runs free of goes unnamed, whatever the daemon enforces.
func TestEnforcedNamesTheLimitsTheCageAsksFor(t *testing.T) {
	limits := size.Limits{Pids: size.Pids}

	got, unenforced := Enforced{}.Apply(limits)

	// Require every limit left out, and the process limit alone named
	if got != (size.Limits{}) || !cmp.Equal(unenforced, []string{"pids"}) {
		t.Errorf("Apply() = %+v, %v, want no limits and pids", got, unenforced)
	}
}
