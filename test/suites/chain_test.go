package suites_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The CLI jobs start as soon as the ready job names their setups, since each further job in the chain waits for a
// runner of its own.
func TestTheCLIJobsWaitForTheReadyJobAlone(t *testing.T) {
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	var doc struct {
		Jobs map[string]struct {
			Needs    []string `yaml:"needs"`
			Strategy struct {
				Matrix struct {
					Setup string `yaml:"setup"`
				} `yaml:"matrix"`
			} `yaml:"strategy"`
		} `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", workflow, err)
	}

	cli := doc.Jobs["cli"]

	// Require the ready job alone, and its setups in the matrix
	if !slices.Equal(cli.Needs, []string{"ready"}) || !strings.Contains(cli.Strategy.Matrix.Setup, "needs.ready.outputs.setups") {
		t.Errorf("%s cli needs %v with setups %q, want ready alone and its setups", workflow, cli.Needs, cli.Strategy.Matrix.Setup)
	}
}
