// Package schema publishes the JSON schemas o3s reads: the settings of a home and the o3s metadata of a dev container
// feature. Both sit side by side at the root of FS, so the feature schema refers to the settings schema as a sibling
// and a feature's repository validates its metadata against the exact rules o3s loads.
package schema

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	// Feature is the schema a feature's o3s metadata follows, written at customizations.o3s of its
	// devcontainer-feature.json.
	Feature = "feature.schema.json"
	// Settings is the schema a home's o3s.json follows, the one o3s writes beside it into .devcontainer.
	Settings = "o3s.schema.json"
)

// FS holds every schema at its root, each named by its file.
//
//go:embed *.schema.json
var FS embed.FS

// compiled holds every schema of FS compiled once, so each validation reuses it.
var compiled = sync.OnceValues(compile)

// compile turns every schema of FS into one a document is checked against, each resolving its references among the
// schemas FS holds.
func compile() (map[string]*jsonschema.Schema, error) {
	names, err := fs.Glob(FS, "*.schema.json")
	// Hand back a package whose schemas stay unlisted
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	// Resolve every reference among the schemas FS holds, and load nothing from elsewhere
	c.UseLoader(jsonschema.SchemeURLLoader{})
	// Register every schema under its file name, so a sibling reference finds it
	for _, name := range names {
		data, err := FS.ReadFile(name)
		// Hand back a schema the package fails to hand over
		if err != nil {
			return nil, err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
		// Hand back a schema that holds invalid JSON
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		// Hand back a schema the compiler refuses to register
		if err := c.AddResource(name, doc); err != nil {
			return nil, err
		}
	}
	schemas := make(map[string]*jsonschema.Schema, len(names))
	// Compile every schema with its siblings in reach
	for _, name := range names {
		s, err := c.Compile(name)
		// Hand back a schema that breaks the JSON Schema rules
		if err != nil {
			return nil, err
		}
		schemas[name] = s
	}
	return schemas, nil
}

// Validate checks a JSON document against the schema of FS that name names, such as Feature or Settings, and hands
// back every rule the document breaks.
func Validate(name string, data []byte) error {
	schemas, err := compiled()
	// Hand back schemas that fail to compile
	if err != nil {
		return err
	}
	s, ok := schemas[name]
	// Turn away a name the package lacks
	if !ok {
		return fmt.Errorf("schema %s: %w", name, fs.ErrNotExist)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	// Turn away a document that holds invalid JSON
	if err != nil {
		return err
	}
	return s.Validate(doc)
}
