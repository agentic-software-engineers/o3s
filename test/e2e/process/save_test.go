//go:build e2e

package process_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/ptytest"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/sops"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// A saved home names the project the cage holds with the remote of its clone, and the work in the cage yet to be
// pushed.
func TestAHomeIsSavedWithTheProjectsOfItsCage(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("DevcontainerUp() = %v, want the stack raised", err)
	}
	// Stop when the project fails to appear
	if _, err := stacktest.O3s(t, "project", "create", fixture.HostedRepo); err != nil {
		t.Fatalf("Setup: o3s project create = %v", err)
	}
	t.Cleanup(func() { _, _ = stacktest.O3s(t, "project", "rm", fixture.HostedRepo, "--yes") })
	clone, remote := "/home/ubuntu/projects/"+fixture.HostedRepo, "https://"+fixture.HostedRepo+".git"
	// Give the project a remote, and a file git has yet to know
	for _, args := range [][]string{{"git", "-C", clone, "remote", "add", "origin", remote}, {"touch", clone + "/new"}} {
		// Stop when the step fails
		if _, err := stacktest.ContainerExecAs(t, raised.ContainerID, fixture.CageUser, args...); err != nil {
			t.Fatalf("Setup: %v = %v", args, err)
		}
	}
	folder := filepath.Join(t.TempDir(), fixture.HomeName)

	out, err := stacktest.O3s(t, "save", folder)

	// Stop when the save fails
	if err != nil {
		t.Fatalf("o3s save = %v\n%s", err, out)
	}
	// Require the work to push named
	if !strings.Contains(out, "Work to push from this machine: ") {
		t.Errorf("o3s save printed %q, want the project with work to push", out)
	}
	rest, err := os.ReadFile(filepath.Join(folder, portable.File))
	// Require the project with its remote
	if err != nil || !strings.Contains(string(rest), `"remote": "`+remote+`"`) {
		t.Errorf("%s = %s, %v, want the remote %s", portable.File, rest, err, remote)
	}
	// Require the settings beside it
	if _, err := config.Load(folder); err != nil {
		t.Errorf("the saved settings = %v, want them to load", err)
	}
}

// The secrets of a saved home open with the key its first save shows, and hold the value of the secret a host carries.
func TestASavedHomesSecretsOpenWithTheKeyItShows(t *testing.T) {
	aBoundSecret(t)
	folder := filepath.Join(t.TempDir(), fixture.HomeName)

	key := savedWithANewKey(t, folder)
	doc, err := os.ReadFile(filepath.Join(folder, portable.SecretsFile))
	// Stop when the secrets are missing
	if err != nil {
		t.Fatalf("read the saved secrets = %v", err)
	}
	// Report a value in the clear
	if strings.Contains(string(doc), fixture.TokenValue) {
		t.Errorf("%s holds the value in the clear", portable.SecretsFile)
	}
	plain, err := sops.Ensured{}.Decrypt(t.Context(), portable.SecretsFile, doc, key)
	// Stop when the key opens nothing
	if err != nil {
		t.Fatalf("Decrypt() = %v, want the key shown to open the secrets", err)
	}
	var got portable.Secrets
	// Require the secret's value
	if err := json.Unmarshal(plain, &got); err != nil || got.Secrets[fixture.Secret] != fixture.TokenValue {
		t.Errorf("the saved secrets hold %d secrets, %v, want the value of %s", len(got.Secrets), err, fixture.Secret)
	}
}

// aBoundSecret stores a secret on this machine and binds it to a host of the test's home.
func aBoundSecret(t *testing.T) {
	t.Helper()
	// Stop when the secret stays unstored
	if _, err := stacktest.O3sReading(t, fixture.TokenValue, "secret", "add", fixture.Secret); err != nil {
		t.Fatalf("Setup: o3s secret add = %v", err)
	}
	// Stop when the host stays closed
	if _, err := stacktest.O3s(t, "firewall", "add", fixture.Host, "--port", "443", "--secret", fixture.Secret); err != nil {
		t.Fatalf("Setup: o3s firewall add = %v", err)
	}
}

// savedWithANewKey saves the test's home in a folder at a terminal, and hands back the key the save shows.
func savedWithANewKey(t *testing.T, folder string) string {
	t.Helper()
	home := stacktest.Home(t)
	// Stop when SOPS stays out of reach, which the save then finds in place
	if _, err := sops.Ensure(t.Context()); err != nil {
		t.Fatalf("Setup: Ensure() = %v", err)
	}
	shown, err := ptytest.Start(home, os.Environ(), 200, fixture.TerminalRows, "o3s", "save", folder, "--new-key")
	// Stop when the save stays unstarted
	if err != nil {
		t.Fatalf("o3s save = %v", err)
	}
	t.Cleanup(shown.Stop)
	// Stop when the save fails or hangs
	if left, err := shown.Left(); !left || err != nil {
		t.Fatalf("o3s save left %t, %v, with\n%s", left, err, shown.Screen())
	}
	return regexp.MustCompile(`AGE-SECRET-KEY-PQ-1\S+`).FindString(shown.Screen())
}

// A home saved on one machine comes back on another one with its settings, its secret and its variable, and its project
// cloned into the new cage.
func TestASavedHomeComesBackOnAnotherMachine(t *testing.T) {
	aBoundSecret(t)
	// Stop when the host the project clones from stays closed
	if _, err := stacktest.O3s(t, "firewall", "add", "github.com", "--port", "443"); err != nil {
		t.Fatalf("Setup: o3s firewall add = %v", err)
	}
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("DevcontainerUp() = %v, want the stack raised", err)
	}
	// Stop when a clone an earlier run left in the projects volume stays
	if _, err := stacktest.ContainerExec(t, raised.ContainerID, "rm", "-rf", stacktest.HelloWorldPath); err != nil {
		t.Fatalf("Setup: clear %s: %v", stacktest.HelloWorldPath, err)
	}
	// Stop when the project fails to land
	if _, err := stacktest.O3s(t, "project", "add", stacktest.HelloWorld); err != nil {
		t.Fatalf("Setup: o3s project add = %v", err)
	}
	folder := filepath.Join(t.TempDir(), fixture.HomeName)
	key := savedWithANewKey(t, folder)
	want, err := config.Load(stacktest.Home(t))
	// Stop when the settings fail to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the first home's project or cage stays
	for _, args := range [][]string{{"project", "rm", stacktest.HelloWorldName, "--yes"}, {"cage", "rm", "--yes"}} {
		// Stop at the first step that fails
		if _, err := stacktest.O3s(t, args...); err != nil {
			t.Fatalf("Setup: o3s %v = %v", args, err)
		}
	}
	state, held := t.TempDir(), t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("O3S_SECRETS_DIR", held)
	t.Cleanup(func() { removeNamed(t) })

	out, err := stacktest.O3sReading(t, key, "init", "--from", folder, "--name", fixture.HomeName, "--dangerously-skip-vm", "--yes")

	// Stop when the home stays unmade
	if err != nil {
		t.Fatalf("o3s init --from = %v", err)
	}
	t.Logf("o3s init --from printed:\n%s", out)
	r, err := homes.Load(fixture.HomeName)
	// Stop when the machine keeps no record of the home
	if err != nil {
		t.Fatalf("Load() = %v", err)
	}
	got, err := config.Load(r.Path)
	// Require the settings, the choice of where the stack runs made anew
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("the settings = %v (-saved +restored):\n%s", err, diff)
	}
	store, err := secrets.Load(filepath.Join(held, secrets.File))
	// Require the secret's value on this machine
	if value, _ := store.Value(fixture.Secret); err != nil || value != fixture.TokenValue {
		t.Errorf("the secret = %v, want the saved value", err)
	}
	cage := strings.TrimSpace(dockerOut(t, "ps", "-q", "--filter", "label=com.docker.compose.project="+r.Stack(), "--filter", "label=com.docker.compose.service=cage"))
	// Require the project's files in the new cage
	if _, err := stacktest.ContainerExec(t, cage, "test", "-f", stacktest.HelloWorldPath+"/README"); err != nil {
		t.Errorf("README in the new cage %q: %v", cage, err)
	}
	listed, err := stacktest.O3s(t, "--home", fixture.HomeName, "project")
	// Require the project listed
	if err != nil || !strings.Contains(listed, stacktest.HelloWorldName+"  "+stacktest.HelloWorldPath) {
		t.Errorf("o3s project = %q, %v, want octocat/Hello-World at %s", listed, err, stacktest.HelloWorldPath)
	}
}

// dockerOut runs docker on this machine and hands back what it printed.
func dockerOut(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", args...).Output()
	// Stop when docker fails
	if err != nil {
		t.Fatalf("docker %s = %v", strings.Join(args, " "), err)
	}
	return string(out)
}

// removeNamed removes what the named home runs: its project, its cage and its host process with its service.
func removeNamed(t *testing.T) {
	t.Helper()
	// Take every step, whichever of them the home still needs
	for _, args := range [][]string{{"project", "rm", stacktest.HelloWorldName, "--yes"}, {"cage", "rm", "--yes"}, {"host", "stop"}, {"host", "uninstall"}} {
		cmd := exec.CommandContext(context.WithoutCancel(t.Context()), "o3s", append([]string{"--home", fixture.HomeName}, args...)...)
		_ = cmd.Run()
	}
}
