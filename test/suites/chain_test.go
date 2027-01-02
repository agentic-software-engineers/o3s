package suites_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// chained is a job with the jobs it waits for, the condition it runs on and the setups it runs once each for.
type chained struct {
	Needs    []string `yaml:"needs"`
	If       string   `yaml:"if"`
	Strategy struct {
		Matrix struct {
			Setup string `yaml:"setup"`
		} `yaml:"matrix"`
	} `yaml:"strategy"`
}

// theChain hands back the check workflow's jobs by name.
func theChain(t *testing.T) map[string]chained {
	t.Helper()
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	var doc struct {
		Jobs map[string]chained `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", workflow, err)
	}
	return doc.Jobs
}

// The CLI jobs start as soon as the ready job names their setups, since each further job in the chain waits for a
// runner of its own.
func TestTheCLIJobsWaitForTheReadyJobAlone(t *testing.T) {
	cli := theChain(t)["cli"]

	// Require the ready job alone, and its setups in the matrix
	if !slices.Equal(cli.Needs, []string{"ready"}) || !strings.Contains(cli.Strategy.Matrix.Setup, "needs.ready.outputs.setups") {
		t.Errorf("%s cli needs %v with setups %q, want ready alone and its setups", workflow, cli.Needs, cli.Strategy.Matrix.Setup)
	}
}

// Each push to main publishes the stack's images it changes, so the CLI jobs of every later run pull them.
func TestAPushToMainPublishesTheStacksImages(t *testing.T) {
	images := theChain(t)["cage-image"]

	// Require the job that pushes the images on a push, which holds no suite that would ask for it
	if !strings.Contains(images.If, "github.event_name == 'push'") {
		t.Errorf("%s cage-image runs if %q, want every push to main among its runs", workflow, images.If)
	}
}
