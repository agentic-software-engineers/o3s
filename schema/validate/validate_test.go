package validate_test

import (
	"fmt"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/schema"
	"github.com/agentic-software-engineers/o3s/schema/validate"
)

// Validate accepts a feature's o3s metadata that follows the schema.
func TestValidateAcceptsAFeature(t *testing.T) {
	data := fmt.Appendf(nil, `{"run": [{"name": %q, "ports": [%d], "description": %q}]}`, fixture.Host, fixture.Port, fixture.FeatureAbout)

	err := validate.Validate(schema.Feature, data)

	// Report metadata the schema turns away
	if err != nil {
		t.Errorf("Validate(%s) = %v, want nil", data, err)
	}
}

// Validate turns away a feature's o3s metadata whose host breaks the rules the settings schema sets for it.
func TestValidateRefusesAFeatureThatBreaksTheSettingsRules(t *testing.T) {
	data := fmt.Appendf(nil, `{"run": [{"name": %q, "ports": [%d], "description": %q}]}`, fixture.Host, fixture.BadPort, fixture.FeatureAbout)

	err := validate.Validate(schema.Feature, data)

	// Report metadata the schema takes
	if err == nil {
		t.Errorf("Validate(%s) = nil, want an error", data)
	}
}

// Validate accepts a home's settings that follow the schema.
func TestValidateAcceptsSettings(t *testing.T) {
	data := fmt.Appendf(nil, `{"hosts": [{"name": %q, "ports": [%d], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port)

	err := validate.Validate(schema.Settings, data)

	// Report settings the schema turns away
	if err != nil {
		t.Errorf("Validate(%s) = %v, want nil", data, err)
	}
}

// Validate turns away settings that name a key the schema lacks.
func TestValidateRefusesUnknownSettings(t *testing.T) {
	data := fmt.Appendf(nil, `{%q: true}`, fixture.Variable)

	err := validate.Validate(schema.Settings, data)

	// Report settings the schema takes
	if err == nil {
		t.Errorf("Validate(%s) = nil, want an error", data)
	}
}

// Validate turns away a document that holds invalid JSON.
func TestValidateRefusesInvalidJSON(t *testing.T) {
	data := []byte(`{`)

	err := validate.Validate(schema.Feature, data)

	// Report a document the schema takes
	if err == nil {
		t.Errorf("Validate(%s) = nil, want an error", data)
	}
}

// Validate turns away a schema name the package lacks.
func TestValidateRefusesAnUnknownSchema(t *testing.T) {
	name := fixture.Variable + ".schema.json"

	err := validate.Validate(name, []byte(`{}`))

	// Report a name the package takes
	if err == nil {
		t.Errorf("Validate(%s) = nil, want an error", name)
	}
}
