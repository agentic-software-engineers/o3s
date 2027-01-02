//go:build !js

package home_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// vscodeSettingsScript is the cage's script that keeps the editor's GitHub sign-in out of git in the cage.
const vscodeSettingsScript = "stack/cage/vscode-settings.sh"

// runVSCodeSettings runs the cage's script on the settings file given, and hands back what it printed and its error.
func runVSCodeSettings(t *testing.T, file string) (string, error) {
	t.Helper()
	// Skip where the JSON reader the cage ships is out of reach
	if _, err := exec.LookPath("yq"); err != nil {
		t.Skip("yq is out of reach")
	}
	cmd := exec.CommandContext(t.Context(), "bash", vscodeSettingsScript)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "O3S_VSCODE_SETTINGS=" + file}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// The cage's VS Code server settings turn the editor's GitHub sign-in off for git, from none and beside the keys the
// user set, which stay.
func TestTheVSCodeSettingsScriptTurnsTheEditorsSignInOffForGit(t *testing.T) {
	tests := []struct {
		name string
		kept string
		want map[string]any
	}{
		{"no settings", "", map[string]any{}},
		{"the user's settings", `{"editor.fontSize": 14, "github.gitAuthentication": true}`, map[string]any{"editor.fontSize": float64(14)}},
	}
	// Check each settings file the cage may hold
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "data", "Machine", "settings.json")
			// Hand the script the settings the user kept, where they kept any
			if tt.kept != "" {
				writeJSON(t, file, tt.kept)
			}

			out, err := runVSCodeSettings(t, file)

			data, _ := os.ReadFile(file)
			var got map[string]any
			// Report settings the script left unreadable
			if jerr := json.Unmarshal(data, &got); err != nil || jerr != nil {
				t.Fatalf("vscode-settings.sh = %v, %s, wrote %q", err, out, data)
			}
			tt.want["github.gitAuthentication"] = false
			tt.want["git.terminalAuthentication"] = false
			// Require each key the script sets and the user kept
			for key, want := range tt.want {
				if got[key] != want {
					t.Errorf("vscode-settings.sh wrote %s = %v, want %v", key, got[key], want)
				}
			}
		})
	}
}

// Settings that fail to read as JSON stay as the user wrote them, and the script fails.
func TestTheVSCodeSettingsScriptKeepsSettingsItFailsToRead(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	kept := "{\n  // " + fixture.Message + "\n  \"editor.fontSize\": 14,\n}\n"
	writeJSON(t, file, kept)

	out, err := runVSCodeSettings(t, file)

	data, _ := os.ReadFile(file)
	// Require the failure and the settings as they were
	if err == nil || string(data) != kept {
		t.Errorf("vscode-settings.sh = %v, %s, left %q, want a failure and %q", err, out, data, kept)
	}
}
