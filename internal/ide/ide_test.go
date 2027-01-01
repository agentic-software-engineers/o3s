package ide_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/ide"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// The cage's SSH address opens the workspace inside the cage over the entry o3s writes for the cage.
func TestSSHURIOpensTheWorkspaceOverTheCagesEntry(t *testing.T) {
	want := "vscode-remote://ssh-remote+" + fixture.VMName + ".cage/home/ubuntu/o3s/o3s.code-workspace"

	// Report a URI that differs
	if got := ide.SSHURI(fixture.VMName+".cage", "o3s.code-workspace"); got != want {
		t.Errorf("SSHURI() = %q, want %q", got, want)
	}
}

// fakes puts commands on PATH, each a shell script the test gives.
func fakes(t *testing.T, scripts map[string]string) {
	t.Helper()
	bin := t.TempDir()
	// Write every fake
	for name, script := range scripts {
		// Stop when the fake stays unwritten
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil { //nolint:gosec // the test runs its fakes
			t.Fatalf("Setup: %v", err)
		}
	}
	t.Setenv("PATH", bin)
}

// aWindows fakes WSL's Windows side, whose local app data and profile sit in the given folder, and hands back that
// folder.
func aWindows(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	fakes(t, map[string]string{
		"cmd.exe": `case "$2" in *LOCALAPPDATA*) echo 'C:\Users\ubuntu\AppData\Local' ;; *) echo 'C:\Users\ubuntu' ;; esac`,
		"wslpath": `[ "$1" = -u ] && case "$2" in *Local) echo '` + dir + `/Local' ;; *) echo '` + dir + `' ;; esac`,
	})
	return dir
}

// Outside WSL VS Code reaches the cage with this machine's SSH client, which reads o3s's entries through the user's
// SSH config, and needs nothing more.
func TestLinuxReachesTheCageWithThisMachinesClient(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("WSL_DISTRO_NAME", "")
	t.Setenv("HOME", t.TempDir())
	env := ide.Detect()

	got, err := env.SSHClient(t.Context())

	// Report a client other than this machine's
	if want := (ide.SSHClient{Dir: paths.SSH(), ClientDir: filepath.ToSlash(paths.SSH()), Config: filepath.Join(os.Getenv("HOME"), ".ssh", "config")}); err != nil || !cmp.Equal(got, want) {
		t.Errorf("SSHClient() = %+v, %v, want %+v", got, err, want)
	}
	// Report a check that asks for something
	if err := env.Check(t.Context()); err != nil || ide.RouteOf(env) != ide.Direct {
		t.Errorf("Check() = %v, RouteOf() = %v, want nil and Direct", err, ide.RouteOf(env))
	}
}

// Under WSL VS Code reaches the cage with the Windows side's SSH client: the entries go in the Windows user's local app
// data, the Windows user's SSH config includes them, and wsl.exe runs o3s in the distribution.
func TestWSLReachesTheCageWithTheWindowsClient(t *testing.T) {
	dir := aWindows(t)
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	env := ide.Detect()

	got, err := env.SSHClient(t.Context())

	want := ide.SSHClient{
		Dir:       dir + "/Local/o3s/ssh",
		ClientDir: "C:/Users/ubuntu/AppData/Local/o3s/ssh",
		Config:    dir + "/.ssh/config",
		Runner:    []string{"C:/Windows/System32/wsl.exe", "-d", "Ubuntu", "--"},
	}
	// Report a client other than the Windows side's
	if err != nil || !cmp.Equal(got, want) {
		t.Errorf("SSHClient() = %+v, %v, want %+v", got, err, want)
	}
	// Report a check that asks for something
	if err := env.Check(t.Context()); err != nil || ide.RouteOf(env) != ide.Direct {
		t.Errorf("Check() = %v, RouteOf() = %v, want nil and Direct", err, ide.RouteOf(env))
	}
}

// aSession puts the test in a session over SSH, naming the given host.
func aSession(t *testing.T, host string) {
	t.Helper()
	t.Setenv("SSH_CONNECTION", fmt.Sprintf("%s %d %s %d", fixture.Address, fixture.Port, fixture.Address, fixture.OtherPort))
	t.Setenv("O3S_SSH_HOST", host)
}

// Over SSH a session that names its host reaches the cage through it, with no SSH client of its own.
func TestSSHReachesTheCageThroughTheHostItNames(t *testing.T) {
	aSession(t, fixture.SSHHost)
	env := ide.Detect()

	// Report a session that reaches the cage over an entry of its own
	if _, err := env.SSHClient(t.Context()); err == nil || ide.RouteOf(env) != ide.ThroughHost {
		t.Errorf("SSHClient() = %v, RouteOf() = %v, want an error and ThroughHost", err, ide.RouteOf(env))
	}
	// Report a check that asks for something
	if err := env.Check(t.Context()); err != nil {
		t.Errorf("Check() = %v, want nil", err)
	}
	// Report a host that differs
	if got := env.SSHHost(); got != fixture.SSHHost {
		t.Errorf("SSHHost() = %q, want %q", got, fixture.SSHHost)
	}
}

// Over SSH the check names the variable for the host where it stays unset, and no route stands.
func TestSSHCheckNamesTheMissingHost(t *testing.T) {
	aSession(t, "")
	env := ide.Detect()

	err := env.Check(t.Context())

	// Report a check that lets the session through or names something else, or a route that stands
	if err == nil || !strings.Contains(err.Error(), "O3S_SSH_HOST") || ide.RouteOf(env) != ide.NoRoute {
		t.Errorf("Check() = %v, RouteOf() = %v, want it to name O3S_SSH_HOST and NoRoute", err, ide.RouteOf(env))
	}
}

// VS Code opens the cage where the route stands and every program it runs on this machine is on PATH: the VS Code CLI
// on this machine, and nothing where o3s prints the entry for the machine a session over SSH comes from.
func TestOpensNeedsTheRouteAndItsPrograms(t *testing.T) {
	tests := []struct {
		name     string
		ssh      bool
		host     string
		programs []string
		want     bool
	}{
		{"this machine with code", false, "", []string{"code"}, true},
		{"this machine without code", false, "", nil, false},
		{"a session naming its host", true, fixture.SSHHost, nil, true},
		{"a session without its host", true, "", []string{"code"}, false},
	}
	// Check every environment
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scripts := map[string]string{}
			// Put every program the case names on PATH
			for _, p := range tt.programs {
				scripts[p] = "exit 0"
			}
			fakes(t, scripts)
			t.Setenv("SSH_CONNECTION", "")
			t.Setenv("WSL_DISTRO_NAME", "")
			// Put the test in a session over SSH where the case asks for one
			if tt.ssh {
				aSession(t, tt.host)
			}

			got := ide.Opens(ide.Detect())

			// Report a verdict that differs
			if got != tt.want {
				t.Errorf("Opens(Detect()) = %v, want %v", got, tt.want)
			}
		})
	}
}
