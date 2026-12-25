// Package validate checks JSON documents against the schemas package schema publishes, each resolving its references
// among its siblings, so a feature's repository runs the exact rules o3s loads.
package validate

import (
	"bytes"
	"fmt"
	"io/fs"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/agentic-software-engineers/o3s/schema"
)

// base is the fixed address every schema is registered under, its file name appended, so a sibling reference
// resolves among them wherever the validator runs.
const base = "https://github.com/agentic-software-engineers/o3s/schema/"

// compiled holds every schema of schema.FS compiled once, so each validation reuses it.
var compiled = sync.OnceValues(compile)

// compile turns every schema of schema.FS into one a document is checked against, each resolving its references
// among the schemas schema.FS holds.
func compile() (map[string]*jsonschema.Schema, error) {
	names, err := fs.Glob(schema.FS, "*.schema.json")
	// Hand back a package whose schemas stay unlisted
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	// Resolve every reference among the schemas schema.FS holds, and load nothing from elsewhere
	c.UseLoader(jsonschema.SchemeURLLoader{})
	// Register every schema at the fixed address, so a sibling reference finds it
	for _, name := range names {
		data, err := schema.FS.ReadFile(name)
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
		if err := c.AddResource(base+name, doc); err != nil {
			return nil, err
		}
	}
	schemas := make(map[string]*jsonschema.Schema, len(names))
	// Compile every schema with its siblings in reach
	for _, name := range names {
		s, err := c.Compile(base + name)
		// Hand back a schema that breaks the JSON Schema rules
		if err != nil {
			return nil, err
		}
		schemas[name] = s
	}
	return schemas, nil
}

// Validate checks a JSON document against the schema of schema.FS that name names, such as schema.Feature or
// schema.Settings, and hands back every rule the document breaks.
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
