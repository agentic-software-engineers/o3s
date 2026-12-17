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
		"a fitting example":             {node: fmt.Sprintf(`{"pattern": "^[a-z.]+$", "examples": [%q]}`, fixture.Host)},
		"a pattern alone":               {node: `{"pattern": "^[a-z.]+$"}`, want: "has no example"},
		"an example that misses":        {node: fmt.Sprintf(`{"pattern": "^[0-9]+$", "examples": [%q]}`, fixture.Host), want: "misses pattern"},
		"an example that meets":         {node: fmt.Sprintf(`{"pattern": "^[a-z.]+$", "not": {"pattern": "com$"}, "x-refused-examples": [%q], "examples": [%q]}`, fixture.Host, fixture.Host), want: "stays apart from"},
		"an example from nowhere":       {node: `{"pattern": "^[a-z.]+$", "examples": ["elsewhere"]}`, want: "holds nowhere"},
		"a refused example":             {node: fmt.Sprintf(`{"pattern": "^[a-z0-9.]+$", "not": {"pattern": "^[0-9.]+$"}, "x-refused-examples": [%q], "examples": [%q]}`, fixture.Address, fixture.Host)},
		"a refusal alone":               {node: fmt.Sprintf(`{"pattern": "^[a-z0-9.]+$", "not": {"pattern": "^[0-9.]+$"}, "examples": [%q]}`, fixture.Host), want: "has no refused example"},
		"a refusal that misses":         {node: fmt.Sprintf(`{"pattern": "^[a-z0-9.]+$", "not": {"pattern": "^[0-9.]+$"}, "x-refused-examples": [%q], "examples": [%q]}`, fixture.Host, fixture.Host), want: "misses pattern"},
		"a refusal the pattern makes":   {node: fmt.Sprintf(`{"pattern": "^[a-z.]+$", "not": {"pattern": "[0-9]"}, "x-refused-examples": [%q], "examples": [%q]}`, fixture.Address, fixture.Host), want: "the pattern refuses already"},
		"examples left in a not":        {node: fmt.Sprintf(`{"pattern": "^[a-z0-9.]+$", "not": {"pattern": "^[0-9.]+$", "examples": [%q]}, "x-refused-examples": [%q], "examples": [%q]}`, fixture.Address, fixture.Address, fixture.Host), at: "/not", want: "JSON Schema drops"},
		"a refusal under branches":      {node: fmt.Sprintf(`{"anyOf": [{"pattern": "^[a-z.]+$", "examples": [%q]}, {"pattern": "^[0-9.]+$", "examples": [%q]}], "not": {"pattern": "^127[.]"}, "x-refused-examples": [%q]}`, fixture.Host, fixture.Address, fixture.LoopbackAddress)},
		"a branch example refused":      {node: fmt.Sprintf(`{"anyOf": [{"pattern": "^[a-z.]+$", "examples": [%q]}, {"pattern": "^[0-9.]+$", "examples": [%q]}], "not": {"pattern": "^(127|192)[.]"}, "x-refused-examples": [%q]}`, fixture.Host, fixture.Address, fixture.LoopbackAddress), want: "stays apart from"},
		"a refusal no branch takes":     {node: fmt.Sprintf(`{"anyOf": [{"pattern": "^[a-z.]+$", "examples": [%q]}], "not": {"pattern": "^127[.]"}, "x-refused-examples": [%q]}`, fixture.Host, fixture.LoopbackAddress), want: "the pattern refuses already"},
		"a description with an address": {node: `{"description": "Reaches 192.0.2.1 alone."}`, want: "names a concrete value"},
		"a description with a range":    {node: `{"description": "Stays apart from 198.18.0.0/15."}`, want: "names a concrete value"},
		"a description with a size":     {node: `{"description": "At most 8GiB."}`, want: "names a concrete value"},
		"a description with a path":     {node: `{"description": "Lands in /etc/example."}`, want: "names a concrete value"},
		"an abstract description":       {node: `{"description": "Reaches an address inside a private network, in whole MiB or GiB."}`},
		"an example of another type":    {node: `{"pattern": "^[a-z.]+$", "examples": [7]}`, want: "names a value other than a string"},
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
