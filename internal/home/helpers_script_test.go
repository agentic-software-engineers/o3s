//go:build !js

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
	"github.com/agentic-software-engineers/o3s/internal/jobcall"
)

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
	// Require each helper on the path, leading to the tool volume
	for _, name := range []string{broker.GitProgram, broker.DockerProgram, jobcall.Program} {
		// Report a helper the path lacks
		if target, err := os.Readlink(filepath.Join(bin, name)); err != nil || target != filepath.Join(tools, name) {
			t.Errorf("%s on the path = %q, %v, want a link to %s", name, target, err, filepath.Join(tools, name))
		}
	}
}
