package host

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/need"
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

// Each process home need names what this Docker has where met, and what to do where missing.
func TestProcessNeedsReadDocker(t *testing.T) {
	const runc, sysbox = `{"runc":{}}`, `{"runc":{},"sysbox-runc":{}}`
	const appArmor, seccomp = `["name=apparmor","name=seccomp,profile=builtin"]`, `["name=seccomp,profile=builtin"]`
	tests := []struct {
		name                              string
		engine, compose, system, runtimes string
		options                           string
		want                              []need.Need
	}{
		{"a Linux Docker with AppArmor", "29.9.3", "5.8.1", "Ubuntu 24.04 LTS", runc, appArmor, []need.Need{
			{Name: "Docker Engine", Met: true, Says: "Docker Engine 29.9.3"},
			{Name: "Compose", Met: true, Says: "Compose 5.8.1"},
			{Name: "Confinement", Met: true, Says: "runc with AppArmor"},
		}},
		{"a Docker with Sysbox", "29.9.3", "5.8.1", "Ubuntu 24.04 LTS", sysbox, seccomp, []need.Need{
			{Name: "Docker Engine", Met: true, Says: "Docker Engine 29.9.3"},
			{Name: "Compose", Met: true, Says: "Compose 5.8.1"},
			{Name: "Confinement", Met: true, Says: "Sysbox runtime"},
		}},
		{"Docker Desktop", "29.9.3", "v5.1.3-desktop.1", "Docker Desktop", runc, seccomp, []need.Need{
			{Name: "Docker Engine", Met: true, Says: "Docker Engine 29.9.3"},
			{Name: "Compose", Met: true, Says: "Compose 5.1.3"},
			{Name: "Confinement", Says: "needs AppArmor or Sysbox: Docker Desktop has neither, use a VM home"},
		}},
		{"an old Docker without AppArmor", "27.5.1", "2.38.2", "Debian GNU/Linux 12", runc, seccomp, []need.Need{
			{Name: "Docker Engine", Says: "fix: update Docker Engine 27.5.1 to 28.0.0 or later"},
			{Name: "Compose", Says: "fix: update the Docker Compose plugin 2.38.2 to 5.1.0 or later"},
			{Name: "Confinement", Says: "needs AppArmor or Sysbox: enable AppArmor in Docker, or install Sysbox"},
		}},
	}
	// Read every Docker
	for _, tt := range tests {
		aDocker(t, tt.engine, tt.compose, tt.system, tt.runtimes, tt.options)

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

// A machine without Docker misses every need, each naming what to do.
func TestProcessNeedsNameAMissingDocker(t *testing.T) {
	aDaemon(t, "exit 1")

	got := ProcessNeeds(t.Context())

	want := []string{
		"fix: install or start Docker Engine 28.0.0 or later",
		"fix: install the Docker Compose plugin 5.1.0 or later",
		"needs AppArmor or Sysbox: install or start Docker first",
	}
	// Require each need missing, with what to do
	for i, n := range got {
		// Report a need that reads as met or names another step
		if n.Met || n.Err == nil || n.Says != want[i] {
			t.Errorf("need %d = %+v, want missing with %q", i, n, want[i])
		}
	}
}

// Where the stack runs on a machine of its own, every need is missing and names that machine.
func TestAwayNeedsNameAMachineWithDocker(t *testing.T) {
	want := []need.Need{
		{Name: "Docker Engine", Says: "needs Docker Engine 28.0.0 or later: install o3s on a machine with Docker"},
		{Name: "Compose", Says: "needs Compose 5.1.0 or later: install o3s on a machine with Docker"},
		{Name: "Confinement", Says: "needs AppArmor or Sysbox: install o3s on a Linux machine with Docker"},
	}

	got := AwayNeeds()

	// Require every need missing with the machine it names
	for i, n := range got {
		// Report a need that differs
		if n.Name != want[i].Name || n.Met || n.Says != want[i].Says || n.Err == nil {
			t.Errorf("need %d = %+v, want %+v", i, n, want[i])
		}
	}
}
