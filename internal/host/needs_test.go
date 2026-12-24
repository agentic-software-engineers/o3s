package host

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// aDocker puts a fake docker on PATH that names the engine's and Compose's versions, the operating system, its
// runtimes and its security options.
func aDocker(t *testing.T, engine, compose, system, runtimes, options string) {
	t.Helper()
	aDaemon(t, `case "$*" in
  version*) echo '`+engine+`' ;;
  "compose version"*) echo '`+compose+`' ;;
  *OperatingSystem*) echo '"`+system+`"' ;;
  *Runtimes*) echo '`+runtimes+`' ;;
  *SecurityOptions*) echo '`+options+`' ;;
esac`)
}

// aServiceManager puts a fake of the user's service manager on PATH, ahead of the fakes there, that runs the script
// for every question.
func aServiceManager(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	// Stand in for the manager of every system that asks one
	for _, name := range []string{"launchctl", "systemctl"} {
		// Stop when the fake stays unwritten
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil { //nolint:gosec // the test runs its fake
			t.Fatalf("Setup: %v", err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// Each process home need names what this Docker has where met, and what to do where missing.
func TestProcessNeedsReadDocker(t *testing.T) {
	const runc, sysbox = `{"runc":{}}`, `{"runc":{},"sysbox-runc":{}}`
	const appArmor, seccomp = `["name=apparmor","name=seccomp,profile=builtin"]`, `["name=seccomp,profile=builtin"]`
	answering := need.Need{Name: "Service manager", Met: true, Says: "your service manager answers"}
	tests := []struct {
		name                              string
		engine, compose, system, runtimes string
		options                           string
		want                              []need.Need
	}{
		{"a Linux Docker with AppArmor", "29.9.3", "5.8.1", "Ubuntu 24.04 LTS", runc, appArmor, []need.Need{
			{Name: "Docker Engine", Software: true, Met: true, Says: "29.9.3"},
			{Name: "Compose", Software: true, Met: true, Says: "5.8.1"},
			{Name: "Confinement", Met: true, Says: "runc with AppArmor"},
			answering,
		}},
		{"a Docker with Sysbox", "29.9.3", "5.8.1", "Ubuntu 24.04 LTS", sysbox, seccomp, []need.Need{
			{Name: "Docker Engine", Software: true, Met: true, Says: "29.9.3"},
			{Name: "Compose", Software: true, Met: true, Says: "5.8.1"},
			{Name: "Confinement", Met: true, Says: "Sysbox runtime"},
			answering,
		}},
		{"Docker Desktop", "29.9.3", "v5.1.3-desktop.1", "Docker Desktop", runc, seccomp, []need.Need{
			{Name: "Docker Engine", Software: true, Met: true, Says: "29.9.3"},
			{Name: "Compose", Software: true, Met: true, Says: "5.1.3"},
			{Name: "Confinement", Says: "needs AppArmor or Sysbox: Docker Desktop has neither, use a VM home"},
			answering,
		}},
		{"an old Docker without AppArmor", "27.5.1", "2.38.2", "Debian GNU/Linux 12", runc, seccomp, []need.Need{
			{Name: "Docker Engine", Software: true, Says: "fix: update Docker Engine 27.5.1 to 28.0.0 or later"},
			{Name: "Compose", Software: true, Says: "fix: update the Docker Compose plugin 2.38.2 to 5.1.0 or later"},
			{Name: "Confinement", Says: "needs AppArmor or Sysbox: enable AppArmor in Docker, or install Sysbox"},
			answering,
		}},
	}
	// Read every Docker
	for _, tt := range tests {
		aDocker(t, tt.engine, tt.compose, tt.system, tt.runtimes, tt.options)
		aServiceManager(t, "exit 0")

		got := ProcessNeeds(t.Context())

		// Require every need as this Docker answers it
		if len(got) != len(tt.want) {
			t.Fatalf("%s: ProcessNeeds() = %+v, want %+v", tt.name, got, tt.want)
		}
		// Compare each need with the one this Docker answers
		for i, n := range got {
			// Report a need that differs, and a missing one without the error its step hands back
			if n.Name != tt.want[i].Name || n.Met != tt.want[i].Met || n.Says != tt.want[i].Says || n.Met == (n.Err != nil) {
				t.Errorf("%s: need %d = %+v, want %+v", tt.name, i, n, tt.want[i])
			}
		}
	}
}

// A machine without Docker misses every need Docker meets, each naming what to do.
func TestProcessNeedsNameAMissingDocker(t *testing.T) {
	aDaemon(t, "exit 1")
	aServiceManager(t, "exit 0")

	got := ProcessNeeds(t.Context())

	want := []string{
		"fix: install or start Docker Engine 28.0.0 or later",
		"fix: install the Docker Compose plugin 5.1.0 or later",
		"needs AppArmor or Sysbox: install or start Docker first",
	}
	// Stop on a list that lacks a need Docker meets
	if len(got) < len(want) {
		t.Fatalf("ProcessNeeds() = %+v, want %d needs of Docker first", got, len(want))
	}
	// Require each need of Docker missing, with what to do
	for i, says := range want {
		// Report a need that reads as met or names another step
		if got[i].Met || got[i].Err == nil || got[i].Says != says {
			t.Errorf("need %d = %+v, want missing with %q", i, got[i], says)
		}
	}
}

// A service manager that answers meets the host process's need.
func TestServiceManagerNamesAManagerThatAnswers(t *testing.T) {
	aServiceManager(t, "exit 0")

	got := ServiceManager(t.Context())

	want := need.Need{Name: "Service manager", Met: true, Says: "your service manager answers"}
	// Report a need other than a met one
	if got != want {
		t.Errorf("ServiceManager() = %+v, want %+v", got, want)
	}
}

// A service manager that stays silent misses the host process's need, with the step that brings it up.
func TestServiceManagerNamesTheStepThatBringsItUp(t *testing.T) {
	aServiceManager(t, "exit 1")

	got := ServiceManager(t.Context())

	var out *supervise.Unreachable
	// Require the need missing, naming the step the manager's error names
	if got.Name != "Service manager" || got.Met || !errors.As(got.Err, &out) || got.Says != "fix: "+out.Step {
		t.Errorf("ServiceManager() = %+v, want missing with the step that brings it up", got)
	}
}

// Where the stack runs on a machine of its own, every need is missing and names that machine.
func TestAwayNeedsNameAMachineWithDocker(t *testing.T) {
	want := []need.Need{
		{Name: "Docker Engine", Software: true, Says: "needs Docker Engine 28.0.0 or later: install o3s on a machine with Docker"},
		{Name: "Compose", Software: true, Says: "needs Compose 5.1.0 or later: install o3s on a machine with Docker"},
		{Name: "Confinement", Says: "needs AppArmor or Sysbox: install o3s on a Linux machine with Docker"},
		{Name: "Service manager", Says: "needs the user's service manager: install o3s on a machine with Docker"},
	}

	got := AwayNeeds()

	// Stop on a list other than the one that names the machine
	if len(got) != len(want) {
		t.Fatalf("AwayNeeds() = %+v, want %+v", got, want)
	}
	// Require every need missing with the machine it names
	for i, n := range got {
		// Report a need that differs
		if n.Name != want[i].Name || n.Met || n.Says != want[i].Says || n.Err == nil {
			t.Errorf("need %d = %+v, want %+v", i, n, want[i])
		}
	}
}

// A VM home needs what its hypervisor needs and the user's service manager for its host process.
func TestVMNeedsAddTheServiceManagerToTheHypervisors(t *testing.T) {
	aServiceManager(t, "exit 0")
	hypervisor := []need.Need{{Name: "/dev/kvm", Met: true}}

	got := VMNeeds(t.Context(), hypervisor)

	want := []need.Need{hypervisor[0], {Name: "Service manager", Met: true, Says: "your service manager answers"}}
	// Report needs other than the hypervisor's followed by the service manager
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("VMNeeds() = %+v, want %+v", got, want)
	}
}
