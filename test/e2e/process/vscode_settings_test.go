//go:build e2e

package process_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// A started cage holds the VS Code server settings that turn the editor's GitHub sign-in off for git, in a file the
// cage's user owns, so git in the cage asks o3s's credential helper.
func TestACageTurnsTheEditorsSignInOffForGit(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "ubuntu", "cat", "/home/ubuntu/.vscode-server/data/Machine/settings.json")

	var settings map[string]any
	// Require both settings off
	if jerr := json.Unmarshal([]byte(out), &settings); err != nil || jerr != nil ||
		settings["github.gitAuthentication"] != false || settings["git.terminalAuthentication"] != false {
		t.Errorf("the cage's VS Code server settings = %q, %v, want github.gitAuthentication and git.terminalAuthentication false", out, err)
	}
	owner, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "stat", "-c", "%U", "/home/ubuntu/.vscode-server/data/Machine/settings.json")
	// Require the file the cage's user's own
	if err != nil || strings.TrimSpace(owner) != "ubuntu" {
		t.Errorf("the settings' owner = %q, %v, want ubuntu", owner, err)
	}
}
