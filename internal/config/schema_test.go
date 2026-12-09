package config_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// theShippedSchema compiles the schema every home receives.
func theShippedSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	data, err := os.ReadFile("../home/stack/o3s.schema.json")
	// Stop when the stack lacks a schema
	if err != nil {
		t.Fatalf("Setup: read the shipped schema: %v", err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	// Stop when the schema holds invalid JSON
	if err != nil {
		t.Fatalf("Setup: read the shipped schema: %v", err)
	}
	c := jsonschema.NewCompiler()
	// Stop when the schema stays unregistered
	if err := c.AddResource("o3s.schema.json", doc); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	schema, err := c.Compile("o3s.schema.json")
	// Stop when the schema breaks the JSON Schema rules
	if err != nil {
		t.Fatalf("Setup: compile the shipped schema: %v", err)
	}
	return schema
}

// check validates a settings file against the schema.
func check(t *testing.T, schema *jsonschema.Schema, data []byte) error {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	// Stop when the settings hold invalid JSON
	if err != nil {
		t.Fatalf("read settings %s: %v", data, err)
	}
	return schema.Validate(doc)
}

// Every settings file o3s writes passes the schema it ships.
func TestTheSchemaAcceptsWhatO3sWrites(t *testing.T) {
	schema := theShippedSchema(t)
	build := config.New()
	_, _ = build.Allow(config.Change{Name: fixture.Host, Phase: config.Build})
	configs := map[string]config.Config{"a build host": build, "a new home": config.New(), "every field": anUnorderedConfig()}
	// Check every config in its own home
	for name, c := range configs {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			// Stop when the settings stay unwritten
			if err := c.Save(home); err != nil {
				t.Fatalf("Setup: %v", err)
			}
			data, _ := os.ReadFile(filepath.Join(home, config.File))

			err := check(t, schema, data)

			// Report a file o3s writes yet its schema turns away
			if err != nil {
				t.Errorf("schema rejects what o3s wrote:\n%s\n%v", data, err)
			}
		})
	}
}

// The schema accepts and turns away exactly the hosts o3s does.
func TestTheSchemaAgreesWithO3s(t *testing.T) {
	schema := theShippedSchema(t)
	changes := map[string]config.Change{
		"domain":                {Name: fixture.Host},
		"wildcard":              {Name: fixture.OtherWildcard},
		"address":               {Name: fixture.Address},
		"range":                 {Name: fixture.Range},
		"uppercase host":        {Name: "Example.com"},
		"wildcard in a label":   {Name: "api.*.example.com"},
		"IPv6 address":          {Name: "::1"},
		"range past 32 bits":    {Name: "192.0.2.0/33"},
		"octet past 255":        {Name: "256.0.0.1"},
		"digits as top level":   {Name: "example.123"},
		"digits leading a name": {Name: "1example.com"},
		"port zero":             {Name: fixture.Host, Ports: []int{0}},
		"port past the range":   {Name: fixture.Host, Ports: []int{65536}},
		"lowercase secret":      {Name: fixture.Subdomain, Secret: "example_token"},
		"unknown inject site":   {Name: fixture.Subdomain, Secret: fixture.Secret, Inject: []string{"cookie"}},
		"inject with a secret":  {Name: fixture.Subdomain, Secret: fixture.Secret, Inject: []string{"header", "body"}},
		"inject alone":          {Name: fixture.Subdomain, Inject: []string{"header"}},
	}
	// Hand every change to o3s and to the schema
	for name, ch := range changes {
		t.Run(name, func(t *testing.T) {
			var c config.Config
			_, o3sErr := c.Allow(ch)
			host := map[string]any{"name": ch.Name, "ports": []int{fixture.Port}, "neededBy": map[string]any{"run": []string{"user"}}}
			// Carry the ports the change names
			if len(ch.Ports) > 0 {
				host["ports"] = ch.Ports
			}
			// Carry the secret the change names
			if ch.Secret != "" {
				host["secret"] = ch.Secret
			}
			// Carry the inject sites the change names
			if len(ch.Inject) > 0 {
				host["inject"] = ch.Inject
			}
			data, _ := json.Marshal(map[string]any{"stores": []any{}, "hosts": []any{host}})

			schemaErr := check(t, schema, data)

			// Require both to agree on the change
			if (o3sErr == nil) != (schemaErr == nil) {
				t.Errorf("o3s says %v, schema says %v", o3sErr, schemaErr)
			}
		})
	}
}

// The schema and o3s each take a host that a phase needs, and turn away one that every phase leaves out.
func TestTheSchemaAgreesOnPhases(t *testing.T) {
	schema := theShippedSchema(t)
	hosts := map[string]map[string]any{
		"build alone":         {"name": fixture.Host, "ports": []int{fixture.Port}, "neededBy": map[string]any{"build": []string{"user"}}},
		"build listed empty":  {"name": fixture.Host, "ports": []int{fixture.Port}, "neededBy": map[string]any{"build": []string{}, "run": []string{"user"}}},
		"neither phase":       {"name": fixture.Host, "ports": []int{fixture.Port}, "neededBy": map[string]any{}},
		"no neededBy":         {"name": fixture.Host, "ports": []int{fixture.Port}},
		"reason listed twice": {"name": fixture.Host, "ports": []int{fixture.Port}, "neededBy": map[string]any{"run": []string{"user", "user"}}},
		"run alone":           {"name": fixture.Host, "ports": []int{fixture.Port}, "neededBy": map[string]any{"run": []string{"user"}}},
		"run and build":       {"name": fixture.Host, "ports": []int{fixture.Port}, "neededBy": map[string]any{"build": []string{"user"}, "run": []string{"user"}}},
		"run listed empty":    {"name": fixture.Host, "ports": []int{fixture.Port}, "neededBy": map[string]any{"build": []string{"user"}, "run": []string{}}},
		"unknown phase":       {"name": fixture.Host, "ports": []int{fixture.Port}, "neededBy": map[string]any{"deploy": []string{"user"}}},
	}
	// Hand every host to o3s and to the schema
	for name, host := range hosts {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			data, _ := json.Marshal(map[string]any{"stores": []any{}, "hosts": []any{host}})
			_ = os.WriteFile(filepath.Join(home, config.File), data, 0o600)
			_, o3sErr := config.Load(home)

			schemaErr := check(t, schema, data)

			// Require both to agree on the host
			if (o3sErr == nil) != (schemaErr == nil) {
				t.Errorf("o3s says %v, schema says %v", o3sErr, schemaErr)
			}
		})
	}
}

// The schema turns away keys outside the ones o3s writes.
func TestTheSchemaTurnsAwayUnknownKeys(t *testing.T) {
	schema := theShippedSchema(t)
	files := map[string]string{
		"top level": `{"stores": [], "hosts": [], "extra": true}`,
		"host":      fmt.Sprintf(`{"stores": [], "hosts": [{"name": %[1]q, "ports": [%[2]d], "neededBy": {"run": ["user"]}, "extra": true}]}`, fixture.Host, fixture.Port),
		"store":     fmt.Sprintf(`{"stores": [{"id": %[1]q, "extra": true}], "hosts": []}`, fixture.Store),
	}
	// Check every place an unknown key can hide
	for name, data := range files {
		t.Run(name, func(t *testing.T) {
			err := check(t, schema, []byte(data))

			// Require the unknown key turned away
			if err == nil {
				t.Errorf("schema accepts an unknown key at the %s", name)
			}
		})
	}
}

// The schema takes unconfined as the one value of appArmorProfile, the opt-out from the cage's own profile.
func TestTheSchemaTakesTheAppArmorOptOut(t *testing.T) {
	schema := theShippedSchema(t)

	opted := check(t, schema, []byte(`{"stores": [], "hosts": [], "appArmorProfile": "unconfined"}`))
	other := check(t, schema, []byte(`{"stores": [], "hosts": [], "appArmorProfile": "o3s-cage"}`))

	// Require the opt-out taken and any other value turned away
	if opted != nil || other == nil {
		t.Errorf("schema on unconfined = %v, on another value = %v, want it taken and turned away", opted, other)
	}
}

// The schema takes process as the one value of isolation, the opt-out from the home's VM.
func TestTheSchemaTakesTheIsolationOptOut(t *testing.T) {
	schema := theShippedSchema(t)

	opted := check(t, schema, []byte(`{"stores": [], "hosts": [], "isolation": "process"}`))
	other := check(t, schema, []byte(`{"stores": [], "hosts": [], "isolation": "vm"}`))

	// Require the opt-out taken and any other value turned away
	if opted != nil || other == nil {
		t.Errorf("schema on process = %v, on another value = %v, want it taken and turned away", opted, other)
	}
}

// The example o3s.json the docs show passes the schema and loads in o3s.
func TestTheDocsExampleHolds(t *testing.T) {
	schema := theShippedSchema(t)
	home := filepath.Join(t.TempDir(), "home")
	// Stop when the home with the example stays unwritten
	if err := os.CopyFS(home, os.DirFS(filepath.Join("testdata", "example"))); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(home, config.File))

	schemaErr := check(t, schema, data)
	_, o3sErr := config.Load(home)

	// Require the example taken by both
	if schemaErr != nil || o3sErr != nil {
		t.Errorf("schema says %v, o3s says %v, want the example taken by both", schemaErr, o3sErr)
	}
}

// The schema and o3s each take ocsf as a switch, and turn away any other kind of value.
func TestTheSchemaAgreesOnTheOCSFSwitch(t *testing.T) {
	schema := theShippedSchema(t)
	values := map[string]string{"off": "false", "on": "true", "text": `"yes"`}
	// Hand every value to o3s and to the schema
	for name, value := range values {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			data := []byte(`{"stores": [], "hosts": [], "ocsf": ` + value + `}`)
			_ = os.WriteFile(filepath.Join(home, config.File), data, 0o600)
			_, o3sErr := config.Load(home)

			schemaErr := check(t, schema, data)

			// Require both to agree on the value
			if (o3sErr == nil) != (schemaErr == nil) {
				t.Errorf("o3s says %v, schema says %v", o3sErr, schemaErr)
			}
		})
	}
}
