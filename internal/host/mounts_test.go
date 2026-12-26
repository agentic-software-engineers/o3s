package host

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	stack "github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// bindSource matches a volume of the stack that mounts a path: a source from a variable, a relative or an absolute
// path, before the colon that leads to the container's side.
var bindSource = regexp.MustCompile(`(?m)^\s*-\s+((?:\$\{[A-Z0-9_]+\}|\.{1,2}/|/)[^:\s]*):`)

// variable matches a variable compose fills in from the values o3s writes.
var variable = regexp.MustCompile(`\$\{([A-Z0-9_]+)\}`)

// mountSources hands back every path the home's stack mounts into its containers, its variables filled in from the
// values o3s wrote and every relative path read from the stack's folder.
func mountSources(t *testing.T, home string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, ".devcontainer", "compose.yaml"))
	// Stop when the stack lacks its compose file
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	var out []string
	// Take every path a volume mounts
	for _, m := range bindSource.FindAllStringSubmatch(string(data), -1) {
		source := variable.ReplaceAllStringFunc(m[1], func(v string) string {
			return valueIn(envFile(home), variable.FindStringSubmatch(v)[1])
		})
		// Read a relative path from the stack's folder, as compose does
		if !filepath.IsAbs(source) {
			source = filepath.Join(home, ".devcontainer", source)
		}
		out = append(out, filepath.Clean(source))
	}
	return out
}

// The stack mounts no folder that is the home's state folder or holds it, as the host keeps the sign-ins' tokens there,
// for a home in the user's folder and one in its VM, with and without a runtime folder for the sockets.
func TestTheStackMountsNoFolderThatHoldsTheHomesState(t *testing.T) {
	tests := map[string]struct {
		vm      bool
		runtime bool
	}{
		"home, runtime folder":    {false, true},
		"home, no runtime folder": {false, false},
		"VM, runtime folder":      {true, true},
		"VM, no runtime folder":   {true, false},
	}
	// Write the stack of every home
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			t.Setenv("XDG_RUNTIME_DIR", "")
			// Give the sockets a runtime folder of their own
			if tt.runtime {
				t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
			}
			r := homes.Record{Name: fixture.HomeName, Path: t.TempDir()}
			// Keep the files of a home in its VM where o3s keeps them on the host
			if tt.vm {
				r.Path = paths.HomeFiles(fixture.HomeName)
			}
			err := os.MkdirAll(r.Path, 0o700)
			// Write the home's stack once its folder stands
			if err == nil {
				_, err = stack.Init(r.Path)
			}
			// Draw the marker the values carry once the home stands
			if err == nil {
				err = Mark(r.Path)
			}
			// Write the values compose reads once the marker stands
			if err == nil {
				_, err = Env(r, Cage{Runtime: "runc", AppArmorProfile: "o3s-cage"})
			}
			// Stop when the home stays unwritten
			if err != nil {
				t.Fatalf("Setup: %v", err)
			}
			state := paths.Home(fixture.HomeName)

			sources := mountSources(t, r.Path)

			// Require mounts to check
			if len(sources) == 0 {
				t.Fatal("the stack mounts no path")
			}
			// Check every mounted path
			for _, source := range sources {
				rel, err := filepath.Rel(source, state)
				// Report a mount that is the state folder or holds it
				if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					t.Errorf("the stack mounts %s, which holds the state folder %s", source, state)
				}
			}
		})
	}
}
