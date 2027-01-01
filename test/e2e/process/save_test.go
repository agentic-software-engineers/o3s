//go:build e2e

package process_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/portable"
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
