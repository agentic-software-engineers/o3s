package home_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/broker"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/jobcall"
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
	cmd.Stdin = strings.NewReader("protocol=https\nhost=" + fixture.Host + "\nusername=" + config.DefaultUsername + "\n\n")

	out, err := cmd.CombinedOutput()

	// Require the marker from o3s's helper and nothing from the user's own
	if err != nil || !strings.Contains(string(out), "password="+fixture.Marker) || strings.Contains(string(out), fixture.SecretValue) {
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

// writeJSON writes a JSON file, making its folder.
func writeJSON(t *testing.T, file, data string) {
	t.Helper()
	// Stop when the file stays unwritten
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil || os.WriteFile(file, []byte(data), 0o600) != nil {
		t.Fatalf("Setup: write %s = %v", file, err)
	}
}

// The cage's script links the helpers onto the path, and writes docker's config with o3s as its credential store,
// keeping every other key of the user's config and of the config docker kept so far, and leaving every other helper
// out.
func TestTheHelpersScriptHandsTheToolsO3sHelpers(t *testing.T) {
	// Skip where the JSON reader the cage ships is out of reach
	if _, err := exec.LookPath("yq"); err != nil {
		t.Skip("yq is out of reach")
	}
	dir := t.TempDir()
	tools, bin, docker := filepath.Join(dir, "tools"), filepath.Join(dir, "bin"), filepath.Join(dir, "docker")
	// Stop when the path stays unmade
	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	user := filepath.Join(dir, ".docker", "config.json")
	writeJSON(t, user, `{"auths":{"`+fixture.Host+`":{"auth":"`+fixture.SecretValue+`","identitytoken":"`+fixture.TokenValue+`"}},"credsStore":"other","credHelpers":{"`+fixture.OtherHost+`":"other"}}`)
	writeJSON(t, filepath.Join(docker, "config.json"), `{"currentContext":"`+fixture.Feature+`"}`)
	cmd := exec.CommandContext(t.Context(), "bash", helpersScript)
	cmd.Env = append(os.Environ(), "O3S_TOOLS_DIR="+tools, "O3S_BIN_DIR="+bin, "O3S_DOCKER_DIR="+docker, "O3S_USER_DOCKER_CONFIG="+user)

	out, err := cmd.CombinedOutput()

	data, _ := os.ReadFile(filepath.Join(docker, "config.json"))
	var got map[string]any
	_ = json.Unmarshal(data, &got)
	_, auths := got["auths"]
	_, helpers := got["credHelpers"]
	// Require o3s as docker's store beside the keys both configs held, and no other helper
	if err != nil || got["credsStore"] != "o3s" || !auths || got["currentContext"] != fixture.Feature || helpers {
		t.Errorf("helpers.sh = %v\n%s\ndocker config = %s, want credsStore o3s beside auths and currentContext alone", err, out, data)
	}
	// Require the user's own tokens left out
	if strings.Contains(string(data), fixture.SecretValue) || strings.Contains(string(data), fixture.TokenValue) {
		t.Errorf("docker config = %s, want the user's tokens left out", data)
	}
	// Require each helper and the job command on the path, leading to the tool volume
	for _, name := range []string{broker.GitProgram, broker.DockerProgram, jobcall.Program} {
		// Report a helper the path lacks
		if target, err := os.Readlink(filepath.Join(bin, name)); err != nil || target != filepath.Join(tools, name) {
			t.Errorf("%s on the path = %q, %v, want a link to %s", name, target, err, filepath.Join(tools, name))
		}
	}
}
