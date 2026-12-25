package schema_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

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

// validator is the package that checks documents against the schemas, which only tests and other modules import.
const validator = "github.com/agentic-software-engineers/o3s/schema/validate"

// The binaries o3s ships read the schemas without linking the validator, so its weight stays out of every download.
func TestTheBinariesLinkNoValidator(t *testing.T) {
	builds := map[string][]string{
		"github.com/agentic-software-engineers/o3s/cmd/o3s":     nil,
		"github.com/agentic-software-engineers/o3s/cmd/o3s-web": {"GOOS=js", "GOARCH=wasm"},
	}

	// List what every build links
	for pkg, env := range builds {
		t.Run(pkg, func(t *testing.T) {
			list := exec.CommandContext(t.Context(), "go", "list", "-deps", pkg)
			list.Env = append(os.Environ(), env...)
			out, err := list.Output()

			// Stop when the build stays unlisted
			if err != nil {
				t.Fatalf("go list -deps %s = %v", pkg, err)
			}
			// Require the validator and the library it builds on left out
			for dep := range strings.FieldsSeq(string(out)) {
				// Flag a package that belongs to the validator
				if dep == validator || strings.HasPrefix(dep, "github.com/santhosh-tekuri/jsonschema") {
					t.Errorf("%s links %s, want the validator left out", pkg, dep)
				}
			}
		})
	}
}
