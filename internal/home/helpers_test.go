package home_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/broker"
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
	script(t, dir, broker.GitProgram, `cat >/dev/null; [ "$1" = get ] && echo password=`+fixture.Marker+"\n")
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
	cmd.Stdin = strings.NewReader("protocol=https\nhost=" + fixture.Host + "\nusername=" + broker.Username + "\n\n")

	out, err := cmd.CombinedOutput()

	// Require the marker from o3s's helper and nothing from the user's own
	if err != nil || !strings.Contains(string(out), "password="+fixture.Marker) || strings.Contains(string(out), fixture.SecretValue) {
		t.Errorf("git credential fill = %v\n%s\nwant the marker from o3s alone", err, out)
	}
}

// The helpers' file points npm and pip at the files the cage's script writes, in the folder it writes them to.
func TestTheHelpersFilePointsNpmAndPipAtTheCredentialsFolder(t *testing.T) {
	set := assignments(t, "helpers.env")

	data := stackFile(t, "cage/helpers.sh")

	// Require both files in the folder the script hands the bridge
	for _, name := range []string{"NETRC", "NPM_CONFIG_GLOBALCONFIG"} {
		// Report a file outside the script's folder
		if dir := filepath.Dir(set[name]); set[name] == "" || !strings.Contains(data, `"${O3S_CREDENTIALS_DIR:-`+dir+`}"`) {
			t.Errorf("%s = %q, want a file in the folder helpers.sh writes", name, set[name])
		}
	}
}

// The cage's script links the helpers onto the path, writes npm's and pip's files, and names o3s as docker's
// credential store while it keeps the rest of docker's config.
func TestTheHelpersScriptHandsTheToolsO3sHelpers(t *testing.T) {
	// Skip where the JSON reader the cage ships is out of reach
	if _, err := exec.LookPath("yq"); err != nil {
		t.Skip("yq is out of reach")
	}
	dir := t.TempDir()
	tools, bin, credentials := filepath.Join(dir, "tools"), filepath.Join(dir, "bin"), filepath.Join(dir, "credentials")
	// Stop when the folders stay unmade
	for _, d := range []string{tools, bin} {
		// Make each folder the script reads or writes
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	script(t, tools, "o3s-bridge", `mkdir -p "$2" && echo "$1" > "$2/ran"`+"\n")
	docker := filepath.Join(dir, ".docker", "config.json")
	// Stop when docker's own config stays unwritten
	if err := os.MkdirAll(filepath.Dir(docker), 0o750); err != nil || os.WriteFile(docker, []byte(`{"auths":{}}`), 0o600) != nil {
		t.Fatalf("Setup: write docker's config = %v", err)
	}
	cmd := exec.CommandContext(t.Context(), "bash", helpersScript)
	cmd.Env = append(os.Environ(), "O3S_TOOLS_DIR="+tools, "O3S_BIN_DIR="+bin, "O3S_CREDENTIALS_DIR="+credentials, "O3S_DOCKER_CONFIG="+docker)

	out, err := cmd.CombinedOutput()

	ran, _ := os.ReadFile(filepath.Join(credentials, "ran"))
	data, _ := os.ReadFile(docker)
	var got map[string]any
	_ = json.Unmarshal(data, &got)
	// Require the bridge asked for the credentials files
	if err != nil || strings.TrimSpace(string(ran)) != "credentials" {
		t.Errorf("helpers.sh = %v\n%s\nthe bridge ran %q, want credentials", err, out, ran)
	}
	// Require o3s as docker's store beside the config it held
	if _, kept := got["auths"]; got["credsStore"] != "o3s" || !kept {
		t.Errorf("docker config = %s, want credsStore o3s beside auths", data)
	}
	// Require each helper on the path, leading to the tool volume
	for _, name := range []string{broker.GitProgram, broker.DockerProgram} {
		// Report a helper the path lacks
		if target, err := os.Readlink(filepath.Join(bin, name)); err != nil || target != filepath.Join(tools, name) {
			t.Errorf("%s on the path = %q, %v, want a link to %s", name, target, err, filepath.Join(tools, name))
		}
	}
}
