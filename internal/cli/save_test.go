package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// aHomeWithProjects works inside a new home with its whole stack, whose workspace lists two projects, and with a
// devcontainer CLI that answers the look at a project: the first names a remote with credentials and holds work to
// push, and the second names no remote.
func aHomeWithProjects(t *testing.T) string {
	t.Helper()
	aHome(t)
	dir, err := os.Getwd()
	// Stop when the home's folder stays unknown
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the settings stay in the stack's way
	if err := os.Remove(filepath.Join(dir, config.File)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the stack stays unwritten
	if _, err := home.Init(dir, false); err != nil {
		t.Fatalf("Setup: Init() = %v", err)
	}
	// Stop when the workspace stays unwritten
	if _, err := home.Seed(dir); err != nil {
		t.Fatalf("Setup: Seed() = %v", err)
	}
	dc, err := devcontainer.Load(dir)
	// Stop when the config fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	dc.SetEnv(fixture.PlainName, fixture.Message)
	// Stop when the config stays unwritten
	if err := dc.Save(dir); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	ws, err := workspace.Load(home.Workspace(dir))
	// Stop when the workspace fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// List both projects
	for _, name := range []string{fixture.Repo, fixture.OtherRepo} {
		r, err := project.Parse(name)
		// Stop when the project stays unlisted
		if err != nil || ws.Add(workspace.Folder{Name: r.FullName(), Path: r.Path()}) != nil {
			t.Fatalf("Setup: list %s = %v", name, err)
		}
	}
	// Stop when the workspace stays unwritten
	if err := ws.Save(home.Workspace(dir)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	bin := t.TempDir()
	answer := "#!/bin/sh\ncase \"$*\" in\n" +
		"up*) echo '{\"containerId\":\"" + fixture.Message + "\"}' ;;\n" +
		"*/" + fixture.Repo + ") printf 'ahead\\nhttps://" + fixture.HelperUser + ":" + fixture.TokenValue + "@" + fixture.Host + "/" + fixture.Repo + ".git\\n' ;;\n" +
		"*/" + fixture.OtherRepo + ") echo even ;;\n" +
		"*) exit 1 ;;\nesac\n"
	// Stop when the CLI stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "devcontainer"), []byte(answer), 0o755); err != nil { //nolint:gosec // the test runs the fake CLI
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	return dir
}

// A saved home holds its settings as they stand and its projects with the address to clone each from, free of
// credentials, and the command names what stays on this machine.
func TestSaveKeepsTheHomeInAFolder(t *testing.T) {
	dir := aHomeWithProjects(t)
	folder := filepath.Join(t.TempDir(), fixture.HomeName)
	var out, errOut strings.Builder

	status := cli.Run(t.Context(), []string{"save", folder}, cli.Streams{In: strings.NewReader(""), Out: &out, Err: &errOut})

	// Stop when the save fails
	if status != 0 {
		t.Fatalf("o3s save = %d, stderr:\n%s", status, errOut.String())
	}
	settings, err := os.ReadFile(filepath.Join(dir, config.File))
	// Stop when the settings fail to read
	if err != nil {
		t.Fatalf("ReadFile() = %v", err)
	}
	saved, err := os.ReadFile(filepath.Join(folder, config.File))
	// Require the settings as the home holds them
	if err != nil || string(saved) != string(settings) {
		t.Errorf("the saved settings = %q, %v, want %q", saved, err, settings)
	}
	rest, err := os.ReadFile(filepath.Join(folder, portable.File))
	want := `{
  "features": {},
  "containerEnv": {
    "` + fixture.PlainName + `": "` + fixture.Message + `"
  },
  "projects": [
    {
      "name": "github.com/` + fixture.Repo + `",
      "remote": "https://` + fixture.Host + `/` + fixture.Repo + `.git"
    }
  ]
}
`
	// Require the project that another machine can clone, without its credentials
	if err != nil || string(rest) != want {
		t.Errorf("%s = %s, %v, want %s", portable.File, rest, err, want)
	}
	// Require a line for each thing that stays
	for _, line := range []string{"Left on this machine: ", "Saved in plain text: " + fixture.PlainName + ". ", "Work to push from this machine: " + fixture.Repo + "\n", "Left out, without a remote to clone from: " + fixture.OtherRepo + "\n"} {
		// Report a line the output lacks
		if !strings.Contains(out.String(), line) {
			t.Errorf("o3s save printed\n%s\nwant %q", out.String(), line)
		}
	}
}

// A folder in the home is turned away before anything is written, whether it exists or not.
func TestSaveTurnsAwayAFolderInTheHome(t *testing.T) {
	dir := aHomeWithProjects(t)
	before, err := os.ReadFile(filepath.Join(dir, config.File))
	// Stop when the settings fail to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Try the home and a folder yet to exist in it
	for _, folder := range []string{".", fixture.HomeName} {
		status, errOut := run(t, "save", folder)

		// Require a usage error that names the home
		if status != 2 || !strings.Contains(errOut, "lies in the home") {
			t.Errorf("o3s save %s = %d, stderr %q, want it turned away", folder, status, errOut)
		}
	}
	after, err := os.ReadFile(filepath.Join(dir, config.File))
	// Require the home as it was
	if err != nil || string(after) != string(before) {
		t.Errorf("the settings = %q, %v, want them as they were", after, err)
	}
}
