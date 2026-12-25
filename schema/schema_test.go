package schema_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/schema"
)

// read hands back a schema in FS as plain JSON.
func read(t *testing.T, name string) any {
	t.Helper()
	data, err := fs.ReadFile(schema.FS, name)
	// Stop when the package lacks the schema
	if err != nil {
		t.Fatalf("Setup: read %s: %v", name, err)
	}
	var doc any
	// Stop when the schema holds invalid JSON
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: read %s: %v", name, err)
	}
	return doc
}

// refs lists every reference a schema node makes, at any depth.
func refs(node any) []string {
	var found []string
	// Gather the references of every object and array the node holds
	switch n := node.(type) {
	case map[string]any:
		// Take the node's own reference and those of its children
		for key, value := range n {
			// Take a reference the node makes itself
			if ref, ok := value.(string); ok && key == "$ref" {
				found = append(found, ref)
				continue
			}
			found = append(found, refs(value)...)
		}
	case []any:
		// Take the references of every item
		for _, item := range n {
			found = append(found, refs(item)...)
		}
	}
	return found
}

// pointed follows a JSON pointer through a document and reports whether it names a value there.
func pointed(doc any, pointer string) bool {
	node := doc
	// Step through every token of the pointer
	for token := range strings.SplitSeq(strings.TrimPrefix(pointer, "/"), "/") {
		object, ok := node.(map[string]any)
		// Report a pointer that runs past the objects the document holds
		if !ok {
			return false
		}
		node, ok = object[token]
		// Report a pointer that names a key the document lacks
		if !ok {
			return false
		}
	}
	return true
}

// The package holds the feature schema and the settings schema side by side at its root.
func TestTheFSHoldsBothSchemasAtItsRoot(t *testing.T) {
	want := []string{schema.Feature, schema.Settings}

	got, err := fs.Glob(schema.FS, "*.schema.json")

	// Stop when the package stays unlisted
	if err != nil {
		t.Fatalf("Glob = %v", err)
	}
	// Require each schema at the root
	for _, name := range want {
		// Flag a schema the root lacks
		if !slices.Contains(got, name) {
			t.Errorf("FS root = %v, want it to hold %s", got, name)
		}
	}
}

// Every reference the feature schema makes to another file names a sibling in the package and a definition it holds.
func TestTheFeatureSchemaRefersToSiblingsInsideFS(t *testing.T) {
	feature := read(t, schema.Feature)

	found := refs(feature)

	// Check every reference that leaves the feature schema
	for _, ref := range found {
		file, pointer, _ := strings.Cut(ref, "#")
		// Leave references inside the feature schema to the validator
		if file == "" {
			continue
		}
		// Flag a reference that leaves the package's root
		if strings.ContainsAny(file, `/\`) {
			t.Errorf("ref %s leaves the package's root, want a sibling", ref)
			continue
		}
		// Flag a reference to a definition the sibling lacks
		if !pointed(read(t, file), pointer) {
			t.Errorf("ref %s names nothing in %s", ref, file)
		}
	}
}

// Validate accepts a feature's o3s metadata that follows the schema.
func TestValidateAcceptsAFeature(t *testing.T) {
	data := fmt.Appendf(nil, `{"run": [{"name": %q, "ports": [%d], "description": %q}]}`, fixture.Host, fixture.Port, fixture.FeatureAbout)

	err := schema.Validate(schema.Feature, data)

	// Report metadata the schema turns away
	if err != nil {
		t.Errorf("Validate(%s) = %v, want nil", data, err)
	}
}

// Validate turns away a feature's o3s metadata whose host breaks the rules the settings schema sets for it.
func TestValidateRefusesAFeatureThatBreaksTheSettingsRules(t *testing.T) {
	data := fmt.Appendf(nil, `{"run": [{"name": %q, "ports": [%d], "description": %q}]}`, fixture.Host, fixture.BadPort, fixture.FeatureAbout)

	err := schema.Validate(schema.Feature, data)

	// Report metadata the schema takes
	if err == nil {
		t.Errorf("Validate(%s) = nil, want an error", data)
	}
}

// Validate accepts a home's settings that follow the schema.
func TestValidateAcceptsSettings(t *testing.T) {
	data := fmt.Appendf(nil, `{"hosts": [{"name": %q, "ports": [%d], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port)

	err := schema.Validate(schema.Settings, data)

	// Report settings the schema turns away
	if err != nil {
		t.Errorf("Validate(%s) = %v, want nil", data, err)
	}
}

// Validate turns away settings that name a key the schema lacks.
func TestValidateRefusesUnknownSettings(t *testing.T) {
	data := fmt.Appendf(nil, `{%q: true}`, fixture.Variable)

	err := schema.Validate(schema.Settings, data)

	// Report settings the schema takes
	if err == nil {
		t.Errorf("Validate(%s) = nil, want an error", data)
	}
}

// Validate turns away a document that holds invalid JSON.
func TestValidateRefusesInvalidJSON(t *testing.T) {
	data := []byte(`{`)

	err := schema.Validate(schema.Feature, data)

	// Report a document the schema takes
	if err == nil {
		t.Errorf("Validate(%s) = nil, want an error", data)
	}
}

// Validate turns away a schema name the package lacks.
func TestValidateRefusesAnUnknownSchema(t *testing.T) {
	name := fixture.Variable + ".schema.json"

	err := schema.Validate(name, []byte(`{}`))

	// Report a name the package takes
	if err == nil {
		t.Errorf("Validate(%s) = nil, want an error", name)
	}
}
