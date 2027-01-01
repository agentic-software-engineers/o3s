//go:build e2e

package process_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/ptytest"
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
	// Stop when the secret stays unstored or unbound
	if _, err := stacktest.O3sReading(t, fixture.TokenValue, "secret", "add", fixture.Secret); err != nil {
		t.Fatalf("Setup: o3s secret add = %v", err)
	}
	t.Cleanup(func() { _, _ = stacktest.O3s(t, "secret", "rm", fixture.Secret, "--yes") })
	// Stop when the host stays closed
	if _, err := stacktest.O3s(t, "firewall", "add", fixture.Host, "--port", "443", "--secret", fixture.Secret); err != nil {
		t.Fatalf("Setup: o3s firewall add = %v", err)
	}
	folder := filepath.Join(t.TempDir(), fixture.HomeName)

	// Stop when SOPS stays out of reach, which the save then finds in place
	if _, err := sops.Ensure(t.Context()); err != nil {
		t.Fatalf("Setup: Ensure() = %v", err)
	}
	shown, err := ptytest.Start(stacktest.Home(t), os.Environ(), 200, fixture.TerminalRows, "o3s", "save", folder, "--new-key")
	// Stop when the save stays unstarted
	if err != nil {
		t.Fatalf("o3s save = %v", err)
	}
	t.Cleanup(shown.Stop)
	// Stop when the save fails or hangs
	if left, err := shown.Left(); !left || err != nil {
		t.Fatalf("o3s save left %t, %v, with\n%s", left, err, shown.Screen())
	}
	key := filepath.Join(t.TempDir(), "key.txt")
	// Stop when the output holds no key
	if err := os.WriteFile(key, []byte(regexp.MustCompile(`AGE-SECRET-KEY-PQ-1\S+`).FindString(shown.Screen())), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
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
