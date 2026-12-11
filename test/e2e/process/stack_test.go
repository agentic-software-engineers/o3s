//go:build e2e

package process_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/restart"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// aStoppedCage raises the test's cage, stops it, and hands it back.
func aStoppedCage(t *testing.T) string {
	t.Helper()
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	// Stop when the cage keeps running
	if _, err := stacktest.O3s(t, "cage", "stop"); err != nil {
		t.Fatalf("Setup: o3s cage stop = %v", err)
	}
	return raised.ContainerID
}

// aMovedStackFile moves a file of the home's stack the way an update that skips the rebuild leaves it.
func aMovedStackFile(t *testing.T) {
	t.Helper()
	path := filepath.Join(stacktest.Home(t), ".devcontainer", "proxy.env")
	data, err := os.ReadFile(path)
	// Stop when the stack's file stays unread
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the stack stays as the cage was made from it
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}

// startedAnew starts the test's cage with o3s and requires it made anew from the stack and the values the home holds,
// the old cage gone.
func startedAnew(t *testing.T, old string) restart.Container {
	t.Helper()
	dir := stacktest.Home(t)
	// Stop when the start fails
	if _, err := stacktest.O3s(t, "cage", "start"); err != nil {
		t.Fatalf("o3s cage start = %v", err)
	}
	env, _ := os.ReadFile(filepath.Join(dir, ".devcontainer", ".env"))
	_, rest, _ := strings.Cut(string(env), home.DigestVariable+"=")
	digest, _, _ := strings.Cut(rest, "\n")
	containers, err := restart.Labeled(t.Context(), dir, "cage", home.StackLabel)
	// Stop on anything but one running cage stamped with the stack the home holds
	if err != nil || len(containers) != 1 || !containers[0].Running || containers[0].Label != digest {
		t.Fatalf("cage containers = %+v, %v, want one running cage stamped %s", containers, err, digest)
	}
	// Require the old cage gone
	if err := exec.CommandContext(t.Context(), "docker", "inspect", old).Run(); err == nil {
		t.Errorf("the cage %s made from the old stack stays", old)
	}
	return containers[0]
}

// A start makes the cage anew from a stack file that changed while the cage stood stopped.
func TestAStartRecreatesACageWhoseStackFileChanged(t *testing.T) {
	old := aStoppedCage(t)
	aMovedStackFile(t)

	startedAnew(t, old)
}

// A start makes the cage anew with a limit the home set while the cage stood stopped.
func TestAStartRecreatesACageWithTheLimitsTheHomeSets(t *testing.T) {
	old := aStoppedCage(t)
	dir := stacktest.Home(t)
	c, err := config.Load(dir)
	// Stop when the settings stay unread
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	c.Resources = &config.Resources{CPUs: fixture.CageCPUs}
	// Stop when the settings stay unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	cage := startedAnew(t, old)

	out, err := stacktest.ContainerExec(t, cage.ID, "printenv", "O3S_CPUS")
	// Require the cage made with the limit the home sets
	if want := strconv.Itoa(fixture.CageCPUs); err != nil || strings.TrimSpace(out) != want {
		t.Errorf("O3S_CPUS in the cage = %q, %v, want %s", out, err, want)
	}
}

// A cage the engine starts on a stack that changed since it was made stops before it starts, and names the rebuild.
func TestACageStartedOnAnotherStackStopsAndNamesTheRebuild(t *testing.T) {
	id := aStoppedCage(t)
	aMovedStackFile(t)
	// Stop when the engine fails to start the cage
	if out, err := exec.CommandContext(t.Context(), "docker", "start", id).CombinedOutput(); err != nil {
		t.Fatalf("docker start = %v\n%s", err, out)
	}

	code, err := exec.CommandContext(t.Context(), "docker", "wait", id).Output()

	logs, _ := exec.CommandContext(t.Context(), "docker", "logs", id).CombinedOutput()
	// Require a cage that ends with a failure that names the rebuild
	if err != nil || strings.TrimSpace(string(code)) == "0" || !strings.Contains(string(logs), "the stack changed since this cage was made, rebuild the cage") {
		t.Errorf("docker wait = %q, %v, logs:\n%s\nwant a failure that names the rebuild", code, err, logs)
	}
}
