package ide_test

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/ide"
)

// The URI names the host's folder in hex, the SSH host VS Code reaches it through, and the workspace inside the cage,
// as VS Code opens it.
func TestURIOpensTheWorkspaceInTheCage(t *testing.T) {
	tests := []struct{ host, sshHost, want string }{
		{"/home/ubuntu/o3s", "", "vscode-remote://dev-container+" + hex.EncodeToString([]byte("/home/ubuntu/o3s")) + "/home/ubuntu/o3s/o3s.code-workspace"},
		{`\\wsl.localhost\Ubuntu\home\ubuntu\o3s`, "", "vscode-remote://dev-container+" + hex.EncodeToString([]byte(`\\wsl.localhost\Ubuntu\home\ubuntu\o3s`)) + "/home/ubuntu/o3s/o3s.code-workspace"},
		{"/home/ubuntu/o3s", fixture.SSHHost, "vscode-remote://dev-container+" + hex.EncodeToString([]byte("/home/ubuntu/o3s")) + "@ssh-remote+" + fixture.SSHHost + "/home/ubuntu/o3s/o3s.code-workspace"},
	}
	// Check every host path
	for _, tt := range tests {
		// Report a URI that differs
		if got := ide.URI(tt.host, tt.sshHost, "o3s.code-workspace"); got != tt.want {
			t.Errorf("URI(%q, %q) = %q, want %q", tt.host, tt.sshHost, got, tt.want)
		}
	}
}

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

// aWindows fakes WSL's Windows side, whose VS Code keeps the given settings, or lacks a settings file where
// they are empty.
func aWindows(t *testing.T, settings string) {
	t.Helper()
	appData := t.TempDir()
	fakes(t, map[string]string{
		"cmd.exe": `echo 'C:\Users\ubuntu\AppData\Roaming'`,
		"wslpath": `[ "$1" = -u ] && echo '` + appData + `'`,
	})
	// Leave VS Code free of settings where the test's settings are empty
	if settings == "" {
		return
	}
	dir := filepath.Join(appData, "Code", "User")
	// Stop when the settings stay unwritten
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the settings stay unwritten
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}

// Under WSL the host path is the folder's Windows form, which the Dev Containers extension reads.
func TestHostPathTakesTheWindowsFormUnderWSL(t *testing.T) {
	fakes(t, map[string]string{"wslpath": `[ "$1" = -w ] && printf '%s\n' '\\wsl.localhost\Ubuntu'"$2"`})
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")

	got, err := ide.Detect().HostPath(t.Context(), "/home/ubuntu/o3s")

	// Report a path that differs
	if want := `\\wsl.localhost\Ubuntu/home/ubuntu/o3s`; err != nil || got != want {
		t.Errorf("HostPath() = %q, %v, want %q", got, err, want)
	}
}

// Outside WSL the host path is the folder as it is, and VS Code is ready as it is.
func TestLinuxKeepsTheFolderAndNeedsNothing(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("WSL_DISTRO_NAME", "")
	env := ide.Detect()

	got, err := env.HostPath(t.Context(), "/home/ubuntu/o3s")

	// Report a path that differs
	if err != nil || got != "/home/ubuntu/o3s" {
		t.Errorf("HostPath() = %q, %v, want the folder itself", got, err)
	}
	// Report a check that asks for something
	if err := env.Check(t.Context()); err != nil {
		t.Errorf("Check() = %v, want nil", err)
	}
}

// Under WSL the check passes where VS Code's settings set executeInWSL true, and names both lines otherwise.
func TestWSLCheckReadsTheSetting(t *testing.T) {
	tests := []struct {
		name, settings string
		ok             bool
	}{
		{"set true, with comments", "{\n  // run the extension's docker in WSL\n  \"dev.containers.executeInWSL\": true,\n}\n", true},
		{"set false", `{"dev.containers.executeInWSL": false}`, false},
		{"missing", `{"editor.fontSize": 14}`, false},
		{"no settings", "", false},
	}
	// Check every settings file
	for _, tt := range tests {
		aWindows(t, tt.settings)
		t.Setenv("SSH_CONNECTION", "")
		t.Setenv("WSL_DISTRO_NAME", "Ubuntu")

		err := ide.Detect().Check(t.Context())

		// Report a setting VS Code holds that the check turns away
		if tt.ok && err != nil {
			t.Errorf("%s: Check() = %v, want nil", tt.name, err)
		}
		// Report a missing setting the check lets through, or an error that lacks either line
		if !tt.ok && (err == nil || !strings.Contains(err.Error(), `"dev.containers.executeInWSL": true`) || !strings.Contains(err.Error(), `"dev.containers.executeInWSLDistro": "Ubuntu"`)) {
			t.Errorf("%s: Check() = %v, want both lines named", tt.name, err)
		}
	}
}

// aSession puts the test in a session over SSH, inside or outside a VS Code window's terminal, naming the given host.
func aSession(t *testing.T, window bool, host string) {
	t.Helper()
	t.Setenv("SSH_CONNECTION", fmt.Sprintf("%s %d %s %d", fixture.Address, fixture.Port, fixture.Address, fixture.OtherPort))
	t.Setenv("O3S_SSH_HOST", host)
	t.Setenv("VSCODE_IPC_HOOK_CLI", "")
	// Hand the terminal a VS Code window where the test asks for one
	if window {
		t.Setenv("VSCODE_IPC_HOOK_CLI", filepath.Join(t.TempDir(), "vscode-ipc.sock"))
	}
}

// Over SSH a Remote-SSH terminal that names its host opens the folder as it is, through that host.
func TestSSHOpensThroughTheHostTheWindowConnectedWith(t *testing.T) {
	aSession(t, true, fixture.SSHHost)
	env := ide.Detect()

	got, err := env.HostPath(t.Context(), "/home/ubuntu/o3s")

	// Report a path that differs
	if err != nil || got != "/home/ubuntu/o3s" {
		t.Errorf("HostPath() = %q, %v, want the folder itself", got, err)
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

// Over SSH the check names the Remote-SSH terminal outside one, and the variable for the host where it stays unset.
func TestSSHCheckNamesWhatIsMissing(t *testing.T) {
	tests := []struct {
		name   string
		window bool
		host   string
		want   string
	}{
		{"plain terminal", false, fixture.SSHHost, "Remote-SSH"},
		{"no host", true, "", "O3S_SSH_HOST"},
	}
	// Check every session
	for _, tt := range tests {
		aSession(t, tt.window, tt.host)

		err := ide.Detect().Check(t.Context())

		// Report a check that lets the session through or names something else
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: Check() = %v, want it to name %s", tt.name, err, tt.want)
		}
	}
}

// A VS Code on this machine reaches a VM over the VM's SSH entry, a Remote-SSH window that names its host reaches it
// through this machine, and every other environment leaves the VM to a terminal.
func TestVMRouteFollowsWhereVSCodeRuns(t *testing.T) {
	tests := []struct {
		name   string
		window bool
		host   string
		vars   map[string]string
		want   ide.Route
	}{
		{"this machine", false, "", map[string]string{"SSH_CONNECTION": "", "WSL_DISTRO_NAME": ""}, ide.Direct},
		{"a Remote-SSH window naming its host", true, fixture.SSHHost, nil, ide.ThroughHost},
		{"a Remote-SSH window without its host", true, "", nil, ide.NoRoute},
		{"a plain SSH terminal", false, fixture.SSHHost, nil, ide.NoRoute},
		{"WSL", false, "", map[string]string{"SSH_CONNECTION": "", "WSL_DISTRO_NAME": "Ubuntu"}, ide.NoRoute},
	}
	// Detect every environment
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			aSession(t, tt.window, tt.host)
			// Set the environment's own variables
			for k, v := range tt.vars {
				t.Setenv(k, v)
			}

			got := ide.VMRoute(ide.Detect())

			// Report a route that differs
			if got != tt.want {
				t.Errorf("VMRoute(Detect()) = %v, want %v", got, tt.want)
			}
		})
	}
}

// VS Code opens a VM's cage where the route stands and every program it runs on this machine is on PATH: the VS Code
// CLI, and Docker's CLI for the route through this machine.
func TestOpensVMNeedsTheRouteAndItsPrograms(t *testing.T) {
	tests := []struct {
		name     string
		window   bool
		host     string
		programs []string
		want     bool
	}{
		{"a Remote-SSH window with code and docker", true, fixture.SSHHost, []string{"code", "docker"}, true},
		{"a Remote-SSH window without docker", true, fixture.SSHHost, []string{"code"}, false},
		{"a Remote-SSH window without its host", true, "", []string{"code", "docker"}, false},
		{"a plain SSH terminal", false, fixture.SSHHost, []string{"code", "docker"}, false},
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
			aSession(t, tt.window, tt.host)

			got := ide.OpensVM(ide.Detect())

			// Report a verdict that differs
			if got != tt.want {
				t.Errorf("OpensVM(Detect()) = %v, want %v", got, tt.want)
			}
		})
	}
}

// Without a route the check names what a Remote-SSH session lacks, and the shell elsewhere, and passes where a route
// stands.
func TestVMCheckNamesWhatTheRouteLacks(t *testing.T) {
	tests := []struct {
		name   string
		window bool
		host   string
		want   string
	}{
		{"a Remote-SSH window naming its host", true, fixture.SSHHost, ""},
		{"a Remote-SSH window without its host", true, "", "O3S_SSH_HOST"},
		{"a plain SSH terminal", false, fixture.SSHHost, "Remote-SSH"},
	}
	// Check every session
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			aSession(t, tt.window, tt.host)

			err := ide.VMCheck(t.Context(), ide.Detect())

			// Report a check that passes or fails against the case
			if (tt.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tt.want) {
				t.Errorf("VMCheck() = %v, want it to name %q", err, tt.want)
			}
		})
	}
}

// The attach URI names the running cage and the Docker context that reaches it, the host the window connected with,
// and the workspace inside the cage.
func TestAttachURIOpensTheRunningCageThroughTheHost(t *testing.T) {
	config := `{"containerName":"/` + fixture.CageContainer + `","settings":{"context":"` + fixture.VMName + `"}}`
	want := "vscode-remote://attached-container+" + hex.EncodeToString([]byte(config)) + "@ssh-remote+" + fixture.SSHHost +
		"/home/ubuntu/o3s/o3s.code-workspace"

	got := ide.AttachURI(fixture.CageContainer, fixture.VMName, fixture.SSHHost, "o3s.code-workspace")

	// Report a URI that differs
	if got != want {
		t.Errorf("AttachURI() = %q, want %q", got, want)
	}
}

// aDocker fakes Docker's CLI, which logs its arguments, knows a context of the VM's name at the given endpoint where
// there is one, and lists the given container.
func aDocker(t *testing.T, endpoint, container string) string {
	t.Helper()
	log := filepath.Join(t.TempDir(), "docker.log")
	fakes(t, map[string]string{"docker": `echo "$@" >> '` + log + `'
case "$1 $2" in
"context inspect") [ -n '` + endpoint + `' ] && echo '` + endpoint + `' ;;
"context create") exit 0 ;;
"context rm") exit 0 ;;
*) if [ -n '` + container + `' ]; then echo '` + container + `'; fi ;;
esac`})
	return log
}

// calls reads the arguments every run of the fake Docker took, one run per line.
func calls(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	// Read a log the fake never wrote as no runs
	if os.IsNotExist(err) {
		return nil
	}
	// Stop when the log stays unread
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// The Docker context of a VM comes to reach the VM's engine over the VM's SSH entry, made where it is missing and
// kept where it reaches the VM already.
func TestDockerContextReachesTheVMOverItsSSHEntry(t *testing.T) {
	tests := []struct {
		name, endpoint string
		create         bool
	}{
		{"a missing context", "", true},
		{"a context that reaches the VM", "ssh://" + fixture.VMName, false},
	}
	// Check every context
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := aDocker(t, tt.endpoint, "")

			err := ide.DockerContext(t.Context(), fixture.VMName)

			created := slices.Contains(calls(t, log), "context create "+fixture.VMName+" --description the engine of the o3s VM "+fixture.VMName+" --docker host=ssh://"+fixture.VMName)
			// Report a context made where it stood, or left missing
			if err != nil || created != tt.create {
				t.Errorf("DockerContext() = %v, created %v, want nil, created %v: %v", err, created, tt.create, calls(t, log))
			}
		})
	}
}

// A context of the VM's name that reaches elsewhere stays as it is, and the error names it.
func TestDockerContextKeepsAContextThatReachesElsewhere(t *testing.T) {
	log := aDocker(t, "ssh://"+fixture.SSHHost, "")

	err := ide.DockerContext(t.Context(), fixture.VMName)

	// Report a context taken over, or an error that leaves it unnamed
	if err == nil || !strings.Contains(err.Error(), fixture.VMName) || slices.ContainsFunc(calls(t, log), func(c string) bool { return strings.HasPrefix(c, "context create") }) {
		t.Errorf("DockerContext() = %v with runs %v, want the context named and kept", err, calls(t, log))
	}
}

// The cage in a VM is the running container of the stack's cage service, found through the VM's Docker context, and
// the error names the start where none runs.
func TestRunningCageFindsTheCageThroughTheContext(t *testing.T) {
	tests := []struct{ name, container string }{
		{"a running cage", fixture.CageContainer},
		{"a stopped cage", ""},
	}
	// Check every cage
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := aDocker(t, "", tt.container)

			got, err := ide.RunningCage(t.Context(), fixture.VMName, "/home/ubuntu/o3s/.devcontainer")

			want := "--context " + fixture.VMName + " ps --filter label=com.docker.compose.project.working_dir=/home/ubuntu/o3s/.devcontainer --filter label=com.docker.compose.service=cage --format {{.Names}}"
			// Report a lookup that took another way
			if !slices.Equal(calls(t, log), []string{want}) {
				t.Errorf("runs = %v, want %q", calls(t, log), want)
			}
			// Report a running cage that stays unfound
			if tt.container != "" && (err != nil || got != tt.container) {
				t.Errorf("RunningCage() = %q, %v, want %q", got, err, tt.container)
			}
			// Report a stopped cage the lookup lets through, or an error that leaves the start unnamed
			if tt.container == "" && (err == nil || !strings.Contains(err.Error(), "o3s cage start")) {
				t.Errorf("RunningCage() = %q, %v, want the start named", got, err)
			}
		})
	}
}

// Removing a VM's Docker context removes the one that reaches the VM, and leaves alone one that reaches elsewhere and
// a machine without Docker's CLI.
func TestRemoveDockerContextTakesOnlyTheVMsOwn(t *testing.T) {
	tests := []struct {
		name, endpoint string
		removed        bool
	}{
		{"the VM's own", "ssh://" + fixture.VMName, true},
		{"one that reaches elsewhere", "ssh://" + fixture.SSHHost, false},
		{"none", "", false},
	}
	// Check every context
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := aDocker(t, tt.endpoint, "")

			err := ide.RemoveDockerContext(t.Context(), fixture.VMName)

			removed := slices.Contains(calls(t, log), "context rm --force "+fixture.VMName)
			// Report a context removed against the case, or a failure
			if err != nil || removed != tt.removed {
				t.Errorf("RemoveDockerContext() = %v, removed %v, want nil, removed %v", err, removed, tt.removed)
			}
		})
	}
}

// A machine without Docker's CLI holds no context to remove.
func TestRemoveDockerContextPassesWithoutDocker(t *testing.T) {
	fakes(t, map[string]string{})

	err := ide.RemoveDockerContext(t.Context(), fixture.VMName)

	// Report a failure where nothing stands to remove
	if err != nil {
		t.Errorf("RemoveDockerContext() = %v, want nil", err)
	}
}
