package suites_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// rerunApart ends a concurrency group with a group of a re-run's own, so a re-run of an older run never stops the newest
// one, whose checks a pull request's required checks read.
const rerunApart = "${{ github.run_attempt != '1' && format('-{0}', github.run_id) || '' }}"

// outsidePushes lets a newer run stop the older one on every event but a push, so main's run finishes and the newest
// push alone waits for it.
const outsidePushes = "${{ github.event_name != 'push' }}"

// concurrency is a workflow's concurrency group and whether a newer run stops the runs in it, as the workflow words it.
type concurrency struct {
	Group  string `yaml:"group"`
	Cancel string `yaml:"cancel-in-progress"`
}

// concurrencyOf reads a workflow's concurrency.
func concurrencyOf(t *testing.T, path string) concurrency {
	t.Helper()
	data, err := os.ReadFile(path)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", path, err)
	}
	var doc struct {
		Concurrency concurrency `yaml:"concurrency"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", path, err)
	}
	return doc.Concurrency
}

// A label starts no run, since the ready job reads the labels as they stand, so a pull request labelled the moment it
// opens, moves or becomes ready starts one run, whose checks its required checks read.
func TestALabelStartsNoRun(t *testing.T) {
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	var doc struct {
		On struct {
			PullRequest struct {
				Types []string `yaml:"types"`
			} `yaml:"pull_request"`
		} `yaml:"on"`
	}
	// Stop when the workflow stays unparsed
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: parse %s = %v", workflow, err)
	}

	got := doc.On.PullRequest.Types

	// Require the events that change the code or its readiness alone
	if want := []string{"opened", "synchronize", "reopened", "ready_for_review"}; !slices.Equal(got, want) {
		t.Errorf("%s pull_request types = %v, want %v", workflow, got, want)
	}
}

// Every first run of a pull request shares one concurrency group, whichever event starts it, so the newest run replaces
// the others.
func TestEveryRunOfAPullRequestSharesOneGroup(t *testing.T) {
	c := concurrencyOf(t, workflow)
	group := strings.TrimSuffix(c.Group, rerunApart)

	// Require the group to name the pull request
	if !strings.Contains(group, "github.event.pull_request.number") {
		t.Errorf("%s group = %q, want it to name the pull request", workflow, group)
	}
	// Require nothing in the group that sets one run of a pull request apart from another
	for _, part := range []string{"github.event.action", "github.run_id"} {
		// Name the part that sets a run apart
		if strings.Contains(group, part) {
			t.Errorf("%s group = %q, want it free of %s", workflow, group, part)
		}
	}
}

// A run of the suites on main finishes before the next one starts, and that one takes the newest commit, so main is
// judged however fast changes land, while a pull request's newest run still replaces the others.
func TestMainsRunFinishesWhileTheNewestCommitWaits(t *testing.T) {
	c := concurrencyOf(t, workflow)

	// Require one group for main's pushes, whose runs nothing stops
	if c.Cancel != outsidePushes || !strings.Contains(c.Group, "github.event_name == 'push' && github.ref") {
		t.Errorf("%s group = %q, cancel-in-progress = %q, want main's pushes in one group and %q", workflow, c.Group, c.Cancel, outsidePushes)
	}
}

// Every workflow that stops a pull request's older runs keeps a re-run apart, so re-running an older run never stops the
// newest one and leaves a required check canceled.
func TestARerunNeverStopsANewerRun(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.yaml"))
	// Stop when the workflows stay unlisted
	if err != nil || len(paths) == 0 {
		t.Fatalf("Setup: list the workflows = %v, %v", paths, err)
	}
	// Check every workflow that groups a pull request's runs and stops the older ones
	for _, path := range paths {
		c := concurrencyOf(t, path)
		// Leave a workflow that never stops a pull request's runs
		if c.Cancel == "" || c.Cancel == "false" || !strings.Contains(c.Group, "github.event.pull_request.number") {
			continue
		}
		// Require the re-run's own group
		if !strings.HasSuffix(c.Group, rerunApart) {
			t.Errorf("%s group = %q, want it to end in %s", filepath.Base(path), c.Group, rerunApart)
		}
	}
}
