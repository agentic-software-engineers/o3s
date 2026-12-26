package home_test

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/broker"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// helpersScript is the cage's script that hands its tools o3s's credential helpers, as the home ships it.
const helpersScript = "stack/cage/helpers.sh"

// script writes an executable shell script into a folder under a name.
func script(t *testing.T, dir, name, body string) {
	t.Helper()
	// Stop when the script stays unwritten
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil { //nolint:gosec // a test's stand-in runs as a program
		t.Fatalf("Setup: write %s = %v", name, err)
	}
}

// The cage loads the helpers' file beside the proxy's, so every process in it reads the same helpers.
func TestTheCageLoadsTheHelpersFile(t *testing.T) {
	compose := stackFile(t, "compose.yaml")

	// Require the file among the cage's variables
	if !strings.Contains(compose, "      - proxy.env\n      - helpers.env\n") {
		t.Errorf("compose.yaml loads no helpers.env beside proxy.env:\n%s", compose)
	}
}

// The cage's git resets the helper list every other file names and asks o3s's helper alone, which answers with the
// marker.
func TestTheCagesGitAsksO3sAlone(t *testing.T) {
	// Skip where git is out of reach
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is out of reach")
	}
	dir := t.TempDir()
	script(t, dir, broker.GitProgram, `cat >/dev/null; [ "$1" = get ] && echo password=`+fixture.SecretMarker+"\n")
	global := filepath.Join(dir, "gitconfig")
	// Stop when the user's own config stays unwritten
	if err := os.WriteFile(global, []byte("[credential]\n\thelper = \"!f() { echo password="+fixture.SecretValue+"; }; f\"\n"), 0o600); err != nil {
		t.Fatalf("Setup: write the user's git config = %v", err)
	}
	cmd := exec.CommandContext(t.Context(), "git", "credential", "fill")
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "GIT_CONFIG_GLOBAL="+global, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	// Set every variable the helpers' file sets
	for name, value := range assignments(t, "helpers.env") {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	cmd.Stdin = strings.NewReader("protocol=https\nhost=" + fixture.Host + "\nusername=" + config.DefaultUsername + "\n\n")

	out, err := cmd.CombinedOutput()

	// Require the marker from o3s's helper and nothing from the user's own
	if err != nil || !strings.Contains(string(out), "password="+fixture.SecretMarker) || strings.Contains(string(out), fixture.SecretValue) {
		t.Errorf("git credential fill = %v\n%s\nwant the marker from o3s alone", err, out)
	}
}

// The helpers' file points npm, pip and docker at the bridge's credentials folder, where the bridge keeps npm's and
// pip's files and the cage's script writes docker's config, out of reach of the user's own docker config.
func TestTheHelpersFilePointsTheToolsAtTheCredentialsFolder(t *testing.T) {
	set := assignments(t, "helpers.env")

	data := stackFile(t, "cage/helpers.sh")

	want := map[string]string{"NETRC": path.Join(broker.Dir, broker.NetrcFile), "NPM_CONFIG_GLOBALCONFIG": path.Join(broker.Dir, broker.NpmrcFile), "DOCKER_CONFIG": path.Join(broker.Dir, "docker")}
	// Require each variable on its file in the folder
	for name, file := range want {
		// Report a variable that points elsewhere
		if set[name] != file {
			t.Errorf("%s = %q, want %q", name, set[name], file)
		}
	}
	// Require the script to write docker's config where the variable points
	if !strings.Contains(data, `"${O3S_DOCKER_DIR:-`+want["DOCKER_CONFIG"]+`}"`) {
		t.Errorf("helpers.sh writes docker's config outside %s", want["DOCKER_CONFIG"])
	}
}
