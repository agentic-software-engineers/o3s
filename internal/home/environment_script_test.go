//go:build !js

package home_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// environmentScript is the cage's script that hands its variables to every SSH session.
const environmentScript = "stack/cage/environment.sh"

// The cage's script writes every variable the cage runs with in double quotes, which pam_env takes off whole, leaves
// the ones that name the session to the session, and names a value pam_env cuts short instead of writing it.
func TestTheEnvironmentScriptHandsTheSessionsTheCagesVariables(t *testing.T) {
	file := filepath.Join(t.TempDir(), "environment")
	cmd := exec.CommandContext(t.Context(), "bash", environmentScript)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=/home/" + fixture.CageUser,
		"HTTPS_PROXY=http://" + fixture.Host + ":3128",
		`GIT_SSH_COMMAND=ssh -o ProxyCommand="connect %h %p"`,
		"GIT_CONFIG_VALUE_0=",
		"NOTE=" + fixture.Message + " # " + fixture.Reply,
		"O3S_ENV_FILE=" + file,
	}

	out, err := cmd.CombinedOutput()

	data, _ := os.ReadFile(file)
	written := string(data)
	// Require each plain value in double quotes, the quotes inside kept
	for _, want := range []string{
		`HTTPS_PROXY="http://` + fixture.Host + `:3128"`,
		`GIT_SSH_COMMAND="ssh -o ProxyCommand="connect %h %p""`,
		`GIT_CONFIG_VALUE_0=""`,
	} {
		// Report a value written otherwise
		if !strings.Contains(written, want+"\n") {
			t.Errorf("environment.sh = %v, wrote:\n%s\nwant the line %s", err, written, want)
		}
	}
	// Require the session's own variables and a value pam_env cuts short left out
	if strings.Contains(written, "HOME=") || strings.Contains(written, "NOTE=") {
		t.Errorf("environment.sh wrote:\n%s\nwant HOME and NOTE left out", written)
	}
	// Require the value left out named
	if !strings.Contains(string(out), "NOTE") {
		t.Errorf("environment.sh printed %q, want NOTE named", out)
	}
}
