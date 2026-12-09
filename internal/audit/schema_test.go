package audit_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// errNoSchema reports an event whose version, class and profiles lie outside the vendored schemas.
var errNoSchema = errors.New("no vendored schema, add it with testdata/ocsf/update.sh")

// errTypeUID reports an event whose type is other than its class times a hundred plus its activity.
var errTypeUID = errors.New("type_uid is not class_uid * 100 + activity_id")

// schemas holds the vendored OCSF schemas by version, class and profiles, as testdata/ocsf/update.sh fetches them.
type schemas map[string]*jsonschema.Schema

// theVendoredSchemas compiles every schema under testdata/ocsf, keyed as the events name their version, class and
// profiles.
func theVendoredSchemas(t *testing.T) schemas {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join("testdata", "ocsf", "v*", "*.json"))
	// Stop where the vendored schemas are missing
	if len(files) == 0 {
		t.Fatal("Setup: no schema under testdata/ocsf")
	}
	out := schemas{}
	// Compile every schema with a compiler of its own, as schemas of one class share their id
	for _, file := range files {
		data, err := os.ReadFile(file)
		// Stop at a schema that fails to read
		if err != nil {
			t.Fatalf("Setup: %v", err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
		// Stop at a schema that holds invalid JSON
		if err != nil {
			t.Fatalf("Setup: read %s: %v", file, err)
		}
		c := jsonschema.NewCompiler()
		// Stop at a schema that stays unregistered
		if err := c.AddResource(file, doc); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		schema, err := c.Compile(file)
		// Stop at a schema that breaks the JSON Schema rules
		if err != nil {
			t.Fatalf("Setup: compile %s: %v", file, err)
		}
		class := doc.(map[string]any)["properties"].(map[string]any)["class_uid"].(map[string]any)["const"]
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		_, profiles, _ := strings.Cut(name, "@")
		out[key(strings.TrimPrefix(filepath.Base(filepath.Dir(file)), "v"), fmt.Sprint(class), strings.Split(profiles, "+"))] = schema
	}
	return out
}

// key names a schema by version, class and profiles in sorted order.
func key(version, class string, profiles []string) string {
	profiles = slices.DeleteFunc(slices.Sorted(slices.Values(profiles)), func(p string) bool { return p == "" })
	return version + "/" + class + "@" + strings.Join(profiles, "+")
}

// check validates an event against the schema of its version, class and profiles, and checks its type against its
// class and activity, which the schemas type as a bare integer.
func (s schemas) check(event map[string]any) error {
	metadata, _ := event["metadata"].(map[string]any)
	version, _ := metadata["version"].(string)
	var profiles []string
	// Read the profiles the event declares
	for _, p := range anySlice(metadata["profiles"]) {
		profiles = append(profiles, fmt.Sprint(p))
	}
	schema, ok := s[key(version, fmt.Sprint(event["class_uid"]), profiles)]
	// Turn away an event outside every vendored schema
	if !ok {
		return fmt.Errorf("%w: version %s, class %v, profiles %v", errNoSchema, version, event["class_uid"], profiles)
	}
	// Turn away an event the schema rejects
	if err := schema.Validate(event); err != nil {
		return err
	}
	class, _ := event["class_uid"].(float64)
	activity, _ := event["activity_id"].(float64)
	typ, _ := event["type_uid"].(float64)
	// Turn away a type other than the class times a hundred plus the activity
	if typ != class*100+activity {
		return fmt.Errorf("%w: %v", errTypeUID, typ)
	}
	return nil
}

// anySlice reads a JSON array, empty for anything else.
func anySlice(v any) []any {
	s, _ := v.([]any)
	return s
}

// The check turns away an event whose type disagrees with its class and activity, and one with an attribute OCSF
// lacks, so a passing event passes for its content.
func TestTheCheckTurnsAwayBrokenEvents(t *testing.T) {
	schemas := theVendoredSchemas(t)
	broken := map[string]func(map[string]any){
		"type off its class": func(e map[string]any) { e["type_uid"] = float64(400199) },
		"unknown attribute":  func(e map[string]any) { e["extra"] = true },
		"unknown profile":    func(e map[string]any) { e["metadata"].(map[string]any)["profiles"] = []any{"host"} },
		"version unvendored": func(e map[string]any) { e["metadata"].(map[string]any)["version"] = "1.0.0" },
	}
	// Break a valid event in every way
	for name, breakIt := range broken {
		t.Run(name, func(t *testing.T) {
			r, out := aRecorder(true)
			decisions["connect allowed"](r)
			event := out.events(t)[0]
			breakIt(event)

			err := schemas.check(event)

			// Require the broken event turned away
			if err == nil {
				t.Errorf("check passes an event with its %s", name)
			}
		})
	}
}
