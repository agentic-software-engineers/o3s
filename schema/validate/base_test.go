package validate

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/schema"
)

// The schemas compile and resolve their siblings with no working folder at all, so nothing reads the disk.
func TestCompileWorksWithoutAWorkingFolder(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// Stop when the working folder stays in place
	if err := os.Remove(dir); err != nil {
		t.Fatalf("Setup: remove the working folder: %v", err)
	}

	schemas, err := compile()

	// Require every schema compiled
	if err != nil || schemas[schema.Feature] == nil || schemas[schema.Settings] == nil {
		t.Errorf("compile() = %v, %v, want both schemas", schemas, err)
	}
}

// A refused document names the schema by its fixed address, the same wherever the validator runs.
func TestValidateNamesTheFixedAddress(t *testing.T) {
	data := fmt.Appendf(nil, `{"run": [{"name": %q, "ports": [%d], "description": %q}]}`, fixture.Host, fixture.BadPort, fixture.FeatureAbout)
	want := "https://github.com/agentic-software-engineers/o3s/schema/feature.schema.json"

	err := Validate(schema.Feature, data)

	// Require the error to name the schema at its fixed address
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Validate(%s) = %v, want an error naming %s", data, err, want)
	}
}
