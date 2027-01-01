package cli_test

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/creack/pty"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/sops"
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

// aSOPS puts a stand-in for the pinned SOPS release in o3s's data folder, which names the recipient it encrypts to on
// a line above the document, and hands the document back to the key file that holds its private half.
func aSOPS(t *testing.T) {
	t.Helper()
	dir := filepath.Join(os.Getenv("XDG_DATA_HOME"), "o3s", "sops", sops.Version())
	// Stop when the folder stays unmade
	if err := os.MkdirAll(dir, 0o700); err != nil { //nolint:gosec // the test makes the folder in its own data folder
		t.Fatalf("Setup: %v", err)
	}
	script := "#!/bin/sh\nshift 2\nif [ \"$1\" = decrypt ]; then grep -q AGE-SECRET-KEY-PQ-1 \"$SOPS_AGE_KEY_FILE\" && tail -n +2; exit; fi\n" +
		"while [ \"$1\" != --age ]; do shift; done\necho \"sealed to $2\"\ncat\n"
	// Stop when the stand-in stays unwritten
	if err := os.WriteFile(filepath.Join(dir, sops.Asset(sops.Version(), runtime.GOOS, runtime.GOARCH)), []byte(script), 0o755); err != nil { //nolint:gosec // the test runs the stand-in
		t.Fatalf("Setup: %v", err)
	}
}

// aSecret stores a secret on a machine of the test's own and binds it to a host of the home.
func aSecret(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("O3S_SECRETS_DIR", dir)
	// Stop when the secret stays unwritten
	if err := os.WriteFile(filepath.Join(dir, secrets.File), []byte(fixture.Secret+"="+fixture.TokenValue+"\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the secret stays unbound
	if status, errOut := run(t, "firewall", "add", fixture.Host, "--secret", fixture.Secret); status != 0 {
		t.Fatalf("Setup: o3s firewall add = %d, %s", status, errOut)
	}
}

// save saves the home in a folder at a terminal and hands back what the command printed there.
func save(t *testing.T, args ...string) string {
	t.Helper()
	// Leave a system without a pseudo-terminal to the others
	if runtime.GOOS == "windows" {
		t.Skip("the test's terminal is Unix's")
	}
	screen, terminal, err := pty.Open()
	// Stop when the terminal fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	defer screen.Close()
	printed := make(chan string)
	go func() {
		// Read until the terminal closes, which ends the read with an error on Linux
		text, _ := io.ReadAll(screen)
		printed <- string(text)
	}()
	var errOut strings.Builder
	status := cli.Run(t.Context(), append([]string{"save"}, args...), cli.Streams{In: strings.NewReader(""), Out: terminal, Err: &errOut})
	_ = terminal.Close()
	out := <-printed
	// Stop when the save fails
	if status != 0 {
		t.Fatalf("o3s save %v = %d, stderr:\n%s", args, status, errOut.String())
	}
	return out
}

// A save that would make a key away from a terminal is turned away before anything is written, and one that keeps its
// key runs there.
func TestSaveMakesAKeyAtATerminalAlone(t *testing.T) {
	aHomeWithProjects(t)
	aSOPS(t)
	aSecret(t)
	folder := filepath.Join(t.TempDir(), fixture.HomeName)

	status, errOut := run(t, "save", folder)

	_, err := os.Stat(folder)
	// Require a usage error and no folder
	if status != 2 || !strings.Contains(errOut, "at a terminal") || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("o3s save = %d, %q, with the folder %v, want it turned away", status, errOut, err)
	}
	save(t, folder)
	// Require the next save to run without one
	if status, errOut := run(t, "save", folder); status != 0 {
		t.Errorf("o3s save with its key kept = %d, %q, want it saved", status, errOut)
	}
}

// A home with a secret makes a key on its first save and shows it once; a later save encrypts to the same key, and
// --new-key makes another.
func TestSaveShowsTheKeyOnce(t *testing.T) {
	aHomeWithProjects(t)
	aSOPS(t)
	aSecret(t)
	folder := filepath.Join(t.TempDir(), fixture.HomeName)
	const private = "AGE-SECRET-KEY-PQ-1"

	first := save(t, folder)
	sealedFirst, err := os.ReadFile(filepath.Join(folder, portable.SecretsFile))
	// Require the key on the first save, and the secrets encrypted
	if strings.Count(first, private) != 1 || err != nil || !strings.HasPrefix(string(sealedFirst), "sealed to age1pq1") {
		t.Errorf("the first save printed\n%s\nand wrote %.40q, %v, want one key and encrypted secrets", first, sealedFirst, err)
	}
	second := save(t, folder)
	sealedSecond, err := os.ReadFile(filepath.Join(folder, portable.SecretsFile))
	// Require the same recipient, its private half kept quiet
	if strings.Contains(second, private) || err != nil || string(sealedSecond) != string(sealedFirst) {
		t.Errorf("the second save printed\n%s\n%v, want the same key and no word of it", second, err)
	}
	third := save(t, folder, "--new-key")
	sealedThird, err := os.ReadFile(filepath.Join(folder, portable.SecretsFile))
	// Require another key
	if strings.Count(third, private) != 1 || err != nil || string(sealedThird) == string(sealedFirst) {
		t.Errorf("the save with --new-key printed\n%s\n%v, want another key", third, err)
	}
	// Look for the secret's value and the private half in each file SOPS leaves alone
	for _, name := range []string{config.File, portable.File} {
		data, err := os.ReadFile(filepath.Join(folder, name))
		// Report a file that holds either
		if err != nil || strings.Contains(string(data), fixture.TokenValue) || strings.Contains(string(data), private) {
			t.Errorf("%s = %q, %v, want neither the value nor the key", name, data, err)
		}
	}
}
