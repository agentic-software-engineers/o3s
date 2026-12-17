package schematest_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/schematest"
)

// Examples names each fault once, under the path of the object that holds it, and passes a schema without one: a
// pattern a value stays apart from shows the values it refuses, as every other pattern shows values that fit it.
func TestExamplesNamesEveryFault(t *testing.T) {
	cases := map[string]struct {
		node string
		at   string
		want string
	}{
		"a fitting example":           {node: fmt.Sprintf(`{"pattern": "^[a-z.]+$", "examples": [%q]}`, fixture.Host)},
		"a pattern alone":             {node: `{"pattern": "^[a-z.]+$"}`, want: "has no example"},
		"an example that misses":      {node: fmt.Sprintf(`{"pattern": "^[0-9]+$", "examples": [%q]}`, fixture.Host), want: "misses pattern"},
		"an example that meets":       {node: fmt.Sprintf(`{"pattern": "^[a-z.]+$", "not": {"pattern": "com$", "examples": [%q]}, "examples": [%q]}`, fixture.Host, fixture.Host), want: "stays apart from"},
		"an example from nowhere":     {node: `{"pattern": "^[a-z.]+$", "examples": ["elsewhere"]}`, want: "holds nowhere"},
		"a refused example":           {node: fmt.Sprintf(`{"pattern": "^[a-z0-9.]+$", "not": {"pattern": "^[0-9.]+$", "examples": [%q]}, "examples": [%q]}`, fixture.Address, fixture.Host)},
		"a refusal alone":             {node: fmt.Sprintf(`{"pattern": "^[a-z0-9.]+$", "not": {"pattern": "^[0-9.]+$"}, "examples": [%q]}`, fixture.Host), at: "/not", want: "has no example"},
		"a refusal that misses":       {node: fmt.Sprintf(`{"pattern": "^[a-z0-9.]+$", "not": {"pattern": "^[0-9.]+$", "examples": [%q]}, "examples": [%q]}`, fixture.Host, fixture.Host), at: "/not", want: "misses pattern"},
		"a refusal the pattern makes": {node: fmt.Sprintf(`{"pattern": "^[a-z.]+$", "not": {"pattern": "[0-9]", "examples": [%q]}, "examples": [%q]}`, fixture.Address, fixture.Host), want: "the pattern refuses already"},
		"an example of another type":  {node: `{"pattern": "^[a-z.]+$", "examples": [7]}`, want: "names a value other than a string"},
	}
	// Check every schema on its own
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			schema := fmt.Sprintf(`{"properties": {"field": %s}}`, c.node)

			faults, err := schematest.Examples([]byte(schema))

			// Stop when the schema stays unread
			if err != nil {
				t.Fatalf("Examples(%s): %v", schema, err)
			}
			// Require no fault where the example fits
			if c.want == "" && len(faults) > 0 {
				t.Errorf("Examples(%s) = %q, want none", schema, faults)
			}
			at := "/properties/field" + c.at + ":"
			// Require the one fault, named at the object that holds it
			if c.want != "" && (len(faults) != 1 || !strings.HasPrefix(faults[0], at) || !strings.Contains(faults[0], c.want)) {
				t.Errorf("Examples(%s) = %q, want one fault at %s naming %q", schema, faults, at, c.want)
			}
		})
	}
}
