package suites_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// A pull request's title is linted as a squash merge lands it on main, with the pull request's number after it, so a
// title the merge queue would turn out for its length fails on the pull request already.
func TestTheTitleLintCountsThePullRequestNumber(t *testing.T) {
	path := filepath.Join(root, ".github", "workflows", "commitlint.yaml")
	data, err := os.ReadFile(path)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", path, err)
	}
	var doc struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string            `yaml:"name"`
				Env  map[string]string `yaml:"env"`
				Run  string            `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", path, err)
	}
	// Look for the step that lints the title
	for _, job := range doc.Jobs {
		for _, step := range job.Steps {
			// Look further past every other step
			if step.Name != "Lint the title" {
				continue
			}
			// Require the title followed by the pull request's number, as the squash commit carries it
			if step.Env["NUMBER"] != "${{ github.event.pull_request.number }}" || !strings.Contains(step.Run, `'%s (#%s)\n' "${TITLE}" "${NUMBER}"`) {
				t.Errorf("Lint the title runs %q with %v, want the title followed by \" (#<number>)\"", step.Run, step.Env)
			}
			return
		}
	}
	t.Errorf("%s holds no step named Lint the title", path)
}
