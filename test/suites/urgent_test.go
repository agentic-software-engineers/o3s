package suites_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"
)

// An urgent mark, which asks homes to stop their work for a restart, comes by hand alone and from main alone: the
// workflow that writes it starts on a dispatch and nothing else, and its job runs only on main.
func TestAnUrgentMarkComesByHandFromMainAlone(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(root, ".github/workflows/vm-image-urgent.yaml"))
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read the workflow = %v", err)
	}
	var doc struct {
		On   map[string]any    `yaml:"on"`
		Jobs map[string]gating `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode the workflow = %v", err)
	}

	// Require a dispatch as the one start
	if got := slices.Sorted(maps.Keys(doc.On)); !slices.Equal(got, []string{"workflow_dispatch"}) {
		t.Errorf("the workflow starts on %v, want a dispatch alone", got)
	}
	// Require the mark's job to run on main alone
	if got := doc.Jobs["mark"].If; got != "github.ref == 'refs/heads/main'" {
		t.Errorf("mark runs if %q, want on main alone", got)
	}
}
