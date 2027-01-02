package registry_test

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/schematest"
	"github.com/agentic-software-engineers/o3s/schema"
	"github.com/agentic-software-engineers/o3s/schema/validate"
)

// check validates a feature's o3s metadata against the schema.
func check(t *testing.T, data []byte) error {
	t.Helper()
	// Stop when the metadata holds invalid JSON
	if !json.Valid(data) {
		t.Fatalf("metadata %s holds invalid JSON", data)
	}
	return validate.Validate(schema.Feature, data)
}

// aHost is a host with every field a host requires.
func aHost() map[string]any {
	return map[string]any{"name": fixture.Host, "ports": []int{fixture.Port}, "description": fixture.FeatureAbout}
}

// aVariable is a variable with every field a variable requires.
func aVariable() map[string]any {
	return map[string]any{"name": fixture.Variable, "value": "${stateDir}", "description": fixture.FeatureAbout}
}

// aFile is a file with every field a file requires.
func aFile() map[string]any {
	return map[string]any{"name": fixture.ManagedFile, "target": fixture.ManagedTarget, "contentFile": fixture.ManagedContent, "description": fixture.FeatureAbout}
}

// aSignIn is a sign-in with every field a sign-in requires.
func aSignIn() map[string]any {
	return map[string]any{"name": fixture.SignIn, "token": fixture.TokenEndpoint, "description": fixture.FeatureAbout}
}

// aKey is a key with every field a key requires.
func aKey() map[string]any {
	return map[string]any{"name": fixture.AgeKey, "kind": fixture.KeyKind}
}

// with hands back the entry with one field set to the value, or left out for nil.
func with(entry map[string]any, key string, value any) map[string]any {
	entry[key] = value
	// Leave the field out where it carries no value
	if value == nil {
		delete(entry, key)
	}
	return entry
}

// Every feature's metadata the registry tests publish passes the schema.
func TestTheFeatureSchemaAcceptsTheTestFeatures(t *testing.T) {
	features := map[string]string{"a tool": aTool}
	// Check the o3s metadata of every feature
	for name, feature := range features {
		t.Run(name, func(t *testing.T) {
			var f struct {
				Customizations struct {
					O3S json.RawMessage `json:"o3s"`
				} `json:"customizations"`
			}
			// Stop when the feature holds invalid JSON
			if err := json.Unmarshal([]byte(feature), &f); err != nil {
				t.Fatalf("Setup: read the feature: %v", err)
			}

			err := check(t, f.Customizations.O3S)

			// Report metadata the registry reads yet the schema turns away
			if err != nil {
				t.Errorf("schema rejects the feature's metadata:\n%s\n%v", f.Customizations.O3S, err)
			}
		})
	}
}

// The schema accepts and turns away exactly the metadata the registry does.
func TestTheFeatureSchemaAgreesWithTheRegistry(t *testing.T) {
	metadata := map[string]map[string]any{
		"build alone":      {"build": []any{aHost()}},
		"every list":       {"build": []any{aHost()}, "env": []any{aVariable()}, "files": []any{aFile()}, "run": []any{aHost()}},
		"files alone":      {"files": []any{aFile()}},
		"job alone":        {"job": []any{aHost()}},
		"keys alone":       {"keys": []any{aKey()}},
		"nothing":          {},
		"sign-ins":         {"oauth": []any{aSignIn()}, "run": []any{aHost()}},
		"verified sign-in": {"oauth": []any{with(aSignIn(), "standins", false)}},
		"revoked sign-in":  {"oauth": []any{with(aSignIn(), "revoke", fixture.RevokeEndpoint)}},
		"minting sign-in":  {"oauth": []any{with(aSignIn(), "keys", []any{map[string]any{"url": fixture.KeyEndpoint, "field": fixture.KeyField}})}},
		"rights":           {"rights": []any{map[string]any{"name": fixture.Secret, "need": []string{fixture.Right}, "read": fixture.RightsRead, "header": fixture.RightsHeader, "link": fixture.TokenSettings}}},
		"sign-in rights":   {"rights": []any{map[string]any{"name": fixture.SignIn, "need": []string{fixture.Right, fixture.OtherRight}}}},
		"run alone":        {"run": []any{aHost()}},
		"run with secrets": {"run": []any{with(aHost(), "secrets", []any{
			map[string]any{"name": fixture.Secret, "inject": []string{fixture.HeaderSite}, "methods": []string{fixture.Method}, "paths": []string{fixture.PathGlob}, "helper": []string{fixture.Helper}, "username": fixture.HelperUser},
			map[string]any{"name": fixture.OtherSecret},
		})}},
		"variables alone": {"env": []any{aVariable()}},
	}
	// Hand every metadata to the registry and to the schema
	for name, o3s := range metadata {
		t.Run(name, func(t *testing.T) {
			r := aRegistry(t)
			data, _ := json.Marshal(o3s)
			feature, _ := json.Marshal(map[string]any{"id": fixture.Feature, "customizations": map[string]any{"o3s": o3s}})
			// Stop when the store fails to publish
			if err := r.PushFeatures("features", string(feature)); err != nil {
				t.Fatalf("Setup: PushFeatures(features) = %v", err)
			}

			_, registryErr := registry.Collection(t.Context(), r.Host+"/features")
			schemaErr := check(t, data)

			// Require both to agree on the metadata
			if (registryErr == nil) != (schemaErr == nil) {
				t.Errorf("registry says %v, schema says %v", registryErr, schemaErr)
			}
		})
	}
}

// The schema turns away metadata the registry reads past, so a feature's author learns of it before o3s does.
func TestTheFeatureSchemaTurnsAwayLooseMetadata(t *testing.T) {
	metadata := map[string]map[string]any{
		"content file above the folder":   {"files": []any{with(aFile(), "contentFile", fixture.EscapingContent)}},
		"content file from the root":      {"files": []any{with(aFile(), "contentFile", "/"+fixture.ManagedContent)}},
		"empty name":                      {"run": []any{with(aHost(), "name", "")}},
		"host name outside the allowlist": {"build": []any{with(aHost(), "name", "bad host!")}},
		"host without ports":              {"run": []any{with(aHost(), "ports", nil)}},
		"port past the range":             {"run": []any{with(aHost(), "ports", []int{65536})}},
		"port zero":                       {"run": []any{with(aHost(), "ports", []int{0})}},
		"relative target":                 {"files": []any{with(aFile(), "target", strings.TrimPrefix(fixture.ManagedTarget, "/"))}},
		"target in the state dir":         {"files": []any{with(aFile(), "target", fixture.StateDirTarget)}},
		"secret with an end":              {"run": []any{with(aHost(), "secrets", []any{map[string]any{"name": fixture.Secret, "expires": fixture.InAnHourText}})}},
		"secret with a lowercase name":    {"run": []any{with(aHost(), "secrets", []any{map[string]any{"name": "example_token"}})}},
		"secret with an unknown helper":   {"run": []any{with(aHost(), "secrets", []any{map[string]any{"name": fixture.Secret, "helper": []string{fixture.UnknownHelper}}})}},
		"secret beside the host":          {"run": []any{with(aHost(), "secret", fixture.Secret)}},
		"unknown key in a file":           {"files": []any{with(aFile(), "extra", true)}},
		"unknown key in a host":           {"run": []any{with(aHost(), "extra", true)}},
		"unknown key in a variable":       {"env": []any{with(aVariable(), "extra", true)}},
		"unknown key on top":              {"extra": true},
		"rights read without a header":    {"rights": []any{map[string]any{"name": fixture.Secret, "read": fixture.RightsRead}}},
		"rights read over plain HTTP":     {"rights": []any{map[string]any{"name": fixture.Secret, "read": "http://" + fixture.Host + "/user", "header": fixture.RightsHeader}}},
		"rights with a lowercase name":    {"rights": []any{map[string]any{"name": "example_token"}}},
		"rights with an unknown key":      {"rights": []any{map[string]any{"name": fixture.Secret, "extra": true}}},
		"sign-in without a description":   {"oauth": []any{with(aSignIn(), "description", nil)}},
		"sign-in without a token":         {"oauth": []any{with(aSignIn(), "token", nil)}},
		"sign-in with a lowercase name":   {"oauth": []any{with(aSignIn(), "name", "example_signin")}},
		"sign-in over plain HTTP":         {"oauth": []any{with(aSignIn(), "token", "http://"+fixture.Host+fixture.EndpointPath)}},
		"sign-in token with a query":      {"oauth": []any{with(aSignIn(), "token", fixture.TokenEndpoint+"?grant=code")}},
		"sign-in with who needs it":       {"oauth": []any{with(aSignIn(), "neededBy", []string{fixture.Feature})}},
		"unknown key in a sign-in":        {"oauth": []any{with(aSignIn(), "extra", true)}},
		"sign-in token on its own port":   {"oauth": []any{with(aSignIn(), "token", "https://"+fixture.Host+":8443"+fixture.EndpointPath)}},
		"sign-in stand-ins as text":       {"oauth": []any{with(aSignIn(), "standins", "no")}},
		"sign-in passing tokens through":  {"oauth": []any{with(aSignIn(), "passthrough", true)}},
		"sign-in key in a nested field":   {"oauth": []any{with(aSignIn(), "keys", []any{map[string]any{"url": fixture.KeyEndpoint, "field": "data.raw_key"}})}},
		"sign-in key over plain HTTP":     {"oauth": []any{with(aSignIn(), "keys", []any{map[string]any{"url": "http://" + fixture.Host + fixture.KeyPath, "field": fixture.KeyField}})}},
		"sign-in revoked over plain HTTP": {"oauth": []any{with(aSignIn(), "revoke", "http://"+fixture.Host+"/oauth/revoke")}},
		"key of an unknown kind":          {"keys": []any{with(aKey(), "kind", "gpg")}},
		"key without a kind":              {"keys": []any{with(aKey(), "kind", nil)}},
		"key named in upper case":         {"keys": []any{with(aKey(), "name", "EXAMPLE_AGE")}},
		"unknown key in a key":            {"keys": []any{with(aKey(), "extra", true)}},
		"job host without ports":          {"job": []any{with(aHost(), "ports", nil)}},
	}
	// Check every metadata against the schema
	for name, o3s := range metadata {
		t.Run(name, func(t *testing.T) {
			data, _ := json.Marshal(o3s)

			err := check(t, data)

			// Require the metadata turned away
			if err == nil {
				t.Errorf("schema accepts %s", data)
			}
		})
	}
}

// Every pattern in the schema shows examples from the fixture set that fit it, which the docs print beside it.
func TestTheSchemaShowsAFittingExampleForEveryPattern(t *testing.T) {
	data, err := fs.ReadFile(schema.FS, schema.Feature)
	// Stop when the package lacks its schema
	if err != nil {
		t.Fatalf("Setup: read the feature schema: %v", err)
	}

	faults, err := schematest.Examples(data)

	// Stop when the schema stays unread
	if err != nil {
		t.Fatalf("Examples: %v", err)
	}
	// Report every example that falls short
	for _, f := range faults {
		t.Error(f)
	}
}
