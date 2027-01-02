package rebuild_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/rebuild"
)

// aCLI writes a fake devcontainer CLI into a folder, recording how it is called.
func aCLI(t *testing.T, dir string) string {
	t.Helper()
	// Stop when the folder fails to appear
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	log := filepath.Join(dir, "calls.log")
	cli := "#!/bin/sh\necho \"$*\" >> " + log + "\necho rebuilt\n"
	// Stop when the fake stays unwritten
	if err := os.WriteFile(filepath.Join(dir, "devcontainer"), []byte(cli), 0o755); err != nil { //nolint:gosec // the test runs its fake
		t.Fatalf("Setup: %v", err)
	}
	return log
}

// The CLI o3s installed in its data folder rebuilds the home's cage the way the editor's rebuild does.
func TestRunRebuildsTheCage(t *testing.T) {
	data := t.TempDir()
	log := aCLI(t, filepath.Join(data, "o3s", "devcontainers", "bin"))
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("PATH", t.TempDir())
	cli, ok := rebuild.CLI()
	// Stop when the CLI stays unfound
	if !ok {
		t.Fatalf("CLI() = false, want the installed CLI")
	}
	var out strings.Builder

	err := rebuild.Run(t.Context(), cli, "/home/ubuntu/o3s", &out)

	// Stop when the rebuild fails
	if err != nil {
		t.Fatalf("Run() = %v", err)
	}
	calls, _ := os.ReadFile(log)
	// Require the rebuild the editor runs
	if got, want := strings.TrimSpace(string(calls)), "up --workspace-folder /home/ubuntu/o3s --log-format json --remove-existing-container"; got != want {
		t.Errorf("devcontainer called with %q, want %q", got, want)
	}
	// Require the CLI's output passed on
	if !strings.Contains(out.String(), "rebuilt") {
		t.Errorf("Run() output = %q, want the CLI's", out.String())
	}
}

// A CLI on PATH serves where o3s's data folder lacks one, and a host lacking both reports the CLI missing.
func TestCLIFindsTheCLIOnPath(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	bin := t.TempDir()
	aCLI(t, bin)
	t.Setenv("PATH", bin)

	_, onPath := rebuild.CLI()
	t.Setenv("PATH", t.TempDir())
	_, without := rebuild.CLI()

	// Require the CLI on PATH found, and missing once PATH lacks it
	if !onPath || without {
		t.Errorf("CLI() on PATH = %v and without = %v, want true and false", onPath, without)
	}
}

// A failing up keeps the output of the command it ran in the log, in the CLI's own records, and hands back its result.
func TestUpKeepsTheFailingCommandsOutputInTheLog(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "devcontainer")
	fake := "#!/bin/sh\n" +
		`printf '{"type":"raw","level":3,"timestamp":0,"text":"` + fixture.Message + `\\n"}\n' >&2` + "\n" +
		`echo '{"outcome":"error"}'` + "\n" +
		"exit 1\n"
	// Stop when the fake stays unwritten
	if err := os.WriteFile(cli, []byte(fake), 0o755); err != nil { //nolint:gosec // the test runs its fake
		t.Fatalf("Setup: %v", err)
	}
	var log strings.Builder

	out, err := rebuild.Up(t.Context(), cli, dir, &log)

	// Require the failure of the CLI's exit
	if _, ok := errors.AsType[*exec.ExitError](err); !ok {
		t.Errorf("Up() error = %v, want the CLI's exit", err)
	}
	// Require the CLI's result
	if got, want := strings.TrimSpace(string(out)), `{"outcome":"error"}`; got != want {
		t.Errorf("Up() = %q, want %q", got, want)
	}
	// Require the command's own output in the log
	if got, want := log.String(), "[1970-01-01T00:00:00.000Z] "+fixture.Message+"\n"; got != want {
		t.Errorf("log = %q, want %q", got, want)
	}
}

// The extensions come from every source of the merged configuration in turn, each once, the later naming taking the
// earlier's place, and a source that names one with a minus takes it out.
func TestExtensionsTakesEverySourceOnce(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "devcontainer")
	fake := "#!/bin/sh\necho \"$*\" > " + filepath.Join(dir, "calls.log") + "\n" +
		`echo '{"mergedConfiguration":{"customizations":{"vscode":[{"extensions":["a.one","b.two"]},{"settings":{}},{"extensions":["A.One@1.0.0","-b.two","c.three"]}]}}}'` + "\n"
	// Stop when the fake stays unwritten
	if err := os.WriteFile(cli, []byte(fake), 0o755); err != nil { //nolint:gosec // the test runs its fake
		t.Fatalf("Setup: %v", err)
	}

	got, err := rebuild.Extensions(t.Context(), cli, "/home/ubuntu/o3s")

	// Report a list that differs
	if want := []string{"A.One@1.0.0", "c.three"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Extensions() = %q, %v, want %q", got, err, want)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls.log"))
	// Require the merged configuration of the home's cage
	if got, want := strings.TrimSpace(string(calls)), "read-configuration --workspace-folder /home/ubuntu/o3s --include-merged-configuration --log-format json"; got != want {
		t.Errorf("devcontainer called with %q, want %q", got, want)
	}
}

// A configuration the CLI fails to read hands back the failure.
func TestExtensionsNamesAConfigurationThatStaysUnread(t *testing.T) {
	cli := filepath.Join(t.TempDir(), "devcontainer")
	// Stop when the fake stays unwritten
	if err := os.WriteFile(cli, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil { //nolint:gosec // the test runs its fake
		t.Fatalf("Setup: %v", err)
	}

	got, err := rebuild.Extensions(t.Context(), cli, "/home/ubuntu/o3s")

	// Report a list where the configuration stays unread
	if err == nil || got != nil {
		t.Errorf("Extensions() = %q, %v, want the failure", got, err)
	}
}
