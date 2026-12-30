package suites_test

import (
	"os"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// Every run of a pull request shares one concurrency group, whichever event or label starts it, so the newest run
// replaces the others and a pull request opened with labels runs its checks once.
func TestEveryRunOfAPullRequestSharesOneGroup(t *testing.T) {
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	var doc struct {
		Concurrency struct {
			Group  string `yaml:"group"`
			Cancel bool   `yaml:"cancel-in-progress"`
		} `yaml:"concurrency"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", workflow, err)
	}

	group := doc.Concurrency.Group

	// Require the group to name the pull request
	if !strings.Contains(group, "github.event.pull_request.number") {
		t.Errorf("%s group = %q, want it to name the pull request", workflow, group)
	}
	// Require nothing in the group that sets one run of a pull request apart from another
	for _, part := range []string{"github.event.action", "github.event.label", "github.run_id"} {
		// Name the part that sets a run apart
		if strings.Contains(group, part) {
			t.Errorf("%s group = %q, want it free of %s", workflow, group, part)
		}
	}
	// Require the newest run to replace the others
	if !doc.Concurrency.Cancel {
		t.Errorf("%s cancel-in-progress = false, want true", workflow)
	}
}
