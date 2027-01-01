package config_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/schematest"
	"github.com/agentic-software-engineers/o3s/schema"
	"github.com/agentic-software-engineers/o3s/schema/validate"
)

// check validates a settings file against the schema.
func check(t *testing.T, data []byte) error {
	t.Helper()
	// Stop when the settings hold invalid JSON
	if !json.Valid(data) {
		t.Fatalf("settings %s hold invalid JSON", data)
	}
	return validate.Validate(schema.Settings, data)
}

// Every settings file o3s writes passes the schema it ships.
func TestTheSchemaAcceptsWhatO3sWrites(t *testing.T) {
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

			err := check(t, data)

			// Report a file o3s writes yet its schema turns away
			if err != nil {
				t.Errorf("schema rejects what o3s wrote:\n%s\n%v", data, err)
			}
		})
	}
}

// The schema accepts and turns away exactly the hosts o3s does.
func TestTheSchemaAgreesWithO3s(t *testing.T) {
	changes := map[string]config.Change{
		"domain":                 {Name: fixture.Host},
		"wildcard":               {Name: fixture.OtherWildcard},
		"address":                {Name: fixture.Address},
		"range":                  {Name: fixture.Range},
		"range of one":           {Name: fixture.Address + "/32"},
		"range past its first":   {Name: fixture.RangeAddress + "/24"},
		"uppercase host":         {Name: "Example.com"},
		"wildcard in a label":    {Name: "api.*.example.com"},
		"IPv6 address":           {Name: "::1"},
		"loopback address":       {Name: fixture.LoopbackAddress},
		"metadata address":       {Name: fixture.MetadataAddress},
		"stand-in address":       {Name: fixture.StandInAddress},
		"every address":          {Name: fixture.EveryAddress},
		"private address":        {Name: fixture.PrivateAddress},
		"digits leading a label": {Name: "0." + fixture.Host},
		"range past 32 bits":     {Name: "192.0.2.0/33"},
		"octet past 255":         {Name: "256.0.0.1"},
		"digits as top level":    {Name: "example.123"},
		"digits leading a name":  {Name: "1example.com"},
		"port zero":              {Name: fixture.Host, Ports: []int{0}},
		"port past the range":    {Name: fixture.Host, Ports: []int{65536}},
		"lowercase secret":       {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: "example_token"}}},
		"unknown inject site":    {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"cookie"}}}},
		"inject with a secret":   {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header", "body"}}}},
		"inject alone":           {Name: fixture.Subdomain, Secrets: []config.Binding{{Inject: []string{"header"}}}},
		"header by its name":     {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}}}},
		"header name with space": {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header:Api Key"}}}},
		"methods":                {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Methods: []string{fixture.Method, fixture.OtherMethod}}}},
		"method with a space":    {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Methods: []string{"GET POST"}}}},
		"path globs":             {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Paths: []string{fixture.PathGlob, fixture.SegmentGlob}}}},
		"path outside the root":  {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Paths: []string{"v4/**"}}}},
		"path with a query":      {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Paths: []string{fixture.InsidePath + "?page=1"}}}},
		"double star in segment": {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Paths: []string{fixture.BrokenGlob}}}},
		"helpers":                {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Helper: []string{fixture.Helper, fixture.OtherHelper}}}},
		"unknown helper":         {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Helper: []string{fixture.UnknownHelper}}}},
		"username":               {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Username: fixture.HelperUser}}},
		"username with a colon":  {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Username: "user:name"}}},
		"binding end":            {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Expires: fixture.InAnHourText}}},
		"binding end malformed":  {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Expires: "tomorrow"}}},
		"cert as the secret":     {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"cert"}}}},
		"cert beside a site":     {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"cert", "header"}}}},
		"binding ports":          {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Ports: []int{fixture.Port}}}},
		"binding port zero":      {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Ports: []int{0}}}},
		"token endpoint":         {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Path: fixture.TokenPath, Spec: config.RegistrySpec}}}},
		"token endpoint glob":    {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Path: fixture.PathGlob, Spec: config.RegistrySpec}}}},
		"token endpoint query":   {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Path: fixture.TokenPath + "?service=1", Spec: config.RegistrySpec}}}},
		"token endpoint no path": {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Spec: config.RegistrySpec}}}},
		"token endpoint spec":    {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Path: fixture.TokenPath, Spec: "saml"}}}},
		"token endpoint oauth":   {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Path: fixture.TokenPath, Spec: "oauth"}}}},
		"token endpoint of cert": {Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"cert"}, Exchange: config.Exchange{Path: fixture.TokenPath, Spec: config.RegistrySpec}}}},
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
			// Carry the secrets the change binds
			if len(ch.Secrets) > 0 {
				host["secrets"] = ch.Secrets
			}
			data, _ := json.Marshal(map[string]any{"stores": []any{}, "hosts": []any{host}})

			schemaErr := check(t, data)

			// Require both to agree on the change
			if (o3sErr == nil) != (schemaErr == nil) {
				t.Errorf("o3s says %v, schema says %v", o3sErr, schemaErr)
			}
		})
	}
}

// o3s alone turns away a range that reaches across a closed network from outside it: the schema's pattern reads where
// a range starts, and o3s reads its width. The schema turns away only what o3s turns away as well.
func TestO3sAloneTurnsAwayARangeAcrossAClosedOne(t *testing.T) {
	// Hand every range to o3s and to the schema
	for _, name := range []string{fixture.WiderThanLoopback, fixture.WiderThanStandIn} {
		t.Run(name, func(t *testing.T) {
			var c config.Config
			_, o3sErr := c.Allow(config.Change{Name: name})
			host := map[string]any{"name": name, "ports": []int{fixture.Port}, "neededBy": map[string]any{"run": []string{"user"}}}
			data, _ := json.Marshal(map[string]any{"stores": []any{}, "hosts": []any{host}})

			schemaErr := check(t, data)

			// Require o3s to turn the range away and the schema to take it
			if o3sErr == nil || schemaErr != nil {
				t.Errorf("o3s says %v, schema says %v, want o3s alone to turn it away", o3sErr, schemaErr)
			}
		})
	}
}

// The schema and o3s each take a host that a phase needs, and turn away one that every phase leaves out.
func TestTheSchemaAgreesOnPhases(t *testing.T) {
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

			schemaErr := check(t, data)

			// Require both to agree on the host
			if (o3sErr == nil) != (schemaErr == nil) {
				t.Errorf("o3s says %v, schema says %v", o3sErr, schemaErr)
			}
		})
	}
}

// The schema turns away keys outside the ones o3s writes.
func TestTheSchemaTurnsAwayUnknownKeys(t *testing.T) {
	files := map[string]string{
		"top level": `{"stores": [], "hosts": [], "extra": true}`,
		"host":      fmt.Sprintf(`{"stores": [], "hosts": [{"name": %[1]q, "ports": [%[2]d], "neededBy": {"run": ["user"]}, "extra": true}]}`, fixture.Host, fixture.Port),
		"store":     fmt.Sprintf(`{"stores": [{"id": %[1]q, "extra": true}], "hosts": []}`, fixture.Store),
		"sign-in":   fmt.Sprintf(`{"stores": [], "hosts": [], "oauth": [{"name": %[1]q, "token": %[2]q, "neededBy": ["user"], "extra": true}]}`, fixture.SignIn, fixture.TokenEndpoint),
	}
	// Check every place an unknown key can hide
	for name, data := range files {
		t.Run(name, func(t *testing.T) {
			err := check(t, []byte(data))

			// Require the unknown key turned away
			if err == nil {
				t.Errorf("schema accepts an unknown key at the %s", name)
			}
		})
	}
}

// The schema and o3s each take both AppArmor profiles, the cage's own and unconfined, and turn away any other.
func TestTheSchemaAgreesOnTheAppArmorProfile(t *testing.T) {
	values := map[string]bool{config.CageProfile: true, config.Unconfined: true, "complain": false}
	// Hand every value to o3s and to the schema
	for value, want := range values {
		t.Run(value, func(t *testing.T) {
			home := t.TempDir()
			data := []byte(`{"hosts": [], "stores": [], "appArmorProfile": "` + value + `"}`)
			_ = os.WriteFile(filepath.Join(home, config.File), data, 0o600)
			_, o3sErr := config.Load(home)

			schemaErr := check(t, data)

			// Require both to take the value exactly where it is one of the two
			if (o3sErr == nil) != want || (schemaErr == nil) != want {
				t.Errorf("o3s says %v, schema says %v, want taken = %v", o3sErr, schemaErr, want)
			}
		})
	}
}

// The schema and o3s each take both isolations, the VM and the process, and turn away any other.
func TestTheSchemaAgreesOnTheIsolation(t *testing.T) {
	values := map[string]bool{config.Process: true, config.VM: true, "container": false}
	// Hand every value to o3s and to the schema
	for value, want := range values {
		t.Run(value, func(t *testing.T) {
			home := t.TempDir()
			data := []byte(`{"hosts": [], "stores": [], "isolation": "` + value + `"}`)
			_ = os.WriteFile(filepath.Join(home, config.File), data, 0o600)
			_, o3sErr := config.Load(home)

			schemaErr := check(t, data)

			// Require both to take the value exactly where it is one of the two
			if (o3sErr == nil) != want || (schemaErr == nil) != want {
				t.Errorf("o3s says %v, schema says %v, want taken = %v", o3sErr, schemaErr, want)
			}
		})
	}
}

// The schema names the default of every setting with a choice of values, the value o3s takes where the file leaves
// the setting out.
func TestTheSchemaNamesTheDefaultOfEveryChoice(t *testing.T) {
	data, _ := fs.ReadFile(schema.FS, schema.Settings)
	var doc struct {
		Properties map[string]struct {
			Enum    []string `json:"enum"`
			Default string   `json:"default"`
		} `json:"properties"`
	}
	// Stop when the schema holds invalid JSON
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	got := map[string]string{"appArmorProfile": doc.Properties["appArmorProfile"].Default, "isolation": doc.Properties["isolation"].Default}

	want := map[string]string{"appArmorProfile": config.CageProfile, "isolation": config.VM}
	// Require each default the value o3s takes for a setting left out
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("schema defaults (-want +got):\n%s", diff)
	}
}

// keysOf lists the keys of a JSON object in the order the text holds them.
func keysOf(t *testing.T, data []byte) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	// Stop when the text opens no object
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("read an object from %s: %v", data, err)
	}
	var keys []string
	// Take every key and skip past its value
	for dec.More() {
		tok, err := dec.Token()
		// Stop when a key fails to read
		if err != nil {
			t.Fatalf("read a key from %s: %v", data, err)
		}
		var value json.RawMessage
		// Stop when a value fails to read
		if err := dec.Decode(&value); err != nil {
			t.Fatalf("read a value from %s: %v", data, err)
		}
		keys = append(keys, tok.(string))
	}
	return keys
}

// schemaKeys lists the settings the shipped schema names, in the order it names them.
func schemaKeys(t *testing.T) []string {
	t.Helper()
	data, _ := fs.ReadFile(schema.FS, schema.Settings)
	var doc struct {
		Properties json.RawMessage `json:"properties"`
	}
	// Stop when the schema holds invalid JSON
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return keysOf(t, doc.Properties)
}

// The schema names its settings in alphabetical order after the schema's own key, so the reader finds each one.
func TestTheSchemaSortsItsSettings(t *testing.T) {
	keys := schemaKeys(t)

	sorted := slices.Sorted(slices.Values(keys[1:]))

	// Require the schema's own key first and the rest sorted
	if diff := cmp.Diff(append([]string{"$schema"}, sorted...), keys); diff != "" {
		t.Errorf("schema settings (-want +got):\n%s", diff)
	}
}

// Saving writes every setting in the order the schema names it, so the file and its schema read alike.
func TestSaveWritesTheSchemasOrder(t *testing.T) {
	home := t.TempDir()
	c := anUnorderedConfig()
	c.AppArmorProfile = config.Unconfined
	c.Isolation = config.Process
	c.OCSF = true
	// Stop when the file stays unwritten
	if err := c.Save(home); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(home, config.File))

	got := keysOf(t, data)

	// Require the file's keys in the schema's order
	if diff := cmp.Diff(schemaKeys(t), got); diff != "" {
		t.Errorf("Save() wrote keys (-schema +file):\n%s", diff)
	}
}

// The example o3s.json the docs show passes the schema and loads in o3s.
func TestTheDocsExampleHolds(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	// Stop when the home with the example stays unwritten
	if err := os.CopyFS(home, os.DirFS(filepath.Join("testdata", "example"))); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(home, config.File))

	schemaErr := check(t, data)
	_, o3sErr := config.Load(home)

	// Require the example taken by both
	if schemaErr != nil || o3sErr != nil {
		t.Errorf("schema says %v, o3s says %v, want the example taken by both", schemaErr, o3sErr)
	}
}

// The schema and o3s each take ocsf as a switch, and turn away any other kind of value.
func TestTheSchemaAgreesOnTheOCSFSwitch(t *testing.T) {
	values := map[string]string{"off": "false", "on": "true", "text": `"yes"`}
	// Hand every value to o3s and to the schema
	for name, value := range values {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			data := []byte(`{"stores": [], "hosts": [], "ocsf": ` + value + `}`)
			_ = os.WriteFile(filepath.Join(home, config.File), data, 0o600)
			_, o3sErr := config.Load(home)

			schemaErr := check(t, data)

			// Require both to agree on the value
			if (o3sErr == nil) != (schemaErr == nil) {
				t.Errorf("o3s says %v, schema says %v", o3sErr, schemaErr)
			}
		})
	}
}

// The schema takes a sign-in in exactly the shapes o3s loads, and turns away every other.
func TestTheSchemaAgreesOnSignIns(t *testing.T) {
	entries := map[string]string{
		"a sign-in":             fmt.Sprintf(`{"name": %q, "token": %q, "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.Feature),
		"lowercase name":        fmt.Sprintf(`{"name": "example_signin", "token": %q, "neededBy": [%q]}`, fixture.TokenEndpoint, fixture.Feature),
		"plain HTTP":            fmt.Sprintf(`{"name": %q, "token": "http://%s%s", "neededBy": [%q]}`, fixture.SignIn, fixture.Host, fixture.EndpointPath, fixture.Feature),
		"token with a query":    fmt.Sprintf(`{"name": %q, "token": "%s?grant=code", "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.Feature),
		"without who needs it":  fmt.Sprintf(`{"name": %q, "token": %q}`, fixture.SignIn, fixture.TokenEndpoint),
		"nobody needs it":       fmt.Sprintf(`{"name": %q, "token": %q, "neededBy": []}`, fixture.SignIn, fixture.TokenEndpoint),
		"with a description":    fmt.Sprintf(`{"name": %q, "token": %q, "neededBy": [%q], "description": "Sign-in"}`, fixture.SignIn, fixture.TokenEndpoint, fixture.Feature),
		"without a token":       fmt.Sprintf(`{"name": %q, "neededBy": [%q]}`, fixture.SignIn, fixture.Feature),
		"token on its own port": fmt.Sprintf(`{"name": %q, "token": "https://%s:8443%s", "neededBy": [%q]}`, fixture.SignIn, fixture.Host, fixture.EndpointPath, fixture.Feature),
		"verified":              fmt.Sprintf(`{"name": %q, "token": %q, "standins": false, "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.Feature),
		"passing through":       fmt.Sprintf(`{"name": %q, "token": %q, "passthrough": true, "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.Feature),
		"stand-ins as text":     fmt.Sprintf(`{"name": %q, "token": %q, "standins": "no", "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.Feature),
		"passthrough as text":   fmt.Sprintf(`{"name": %q, "token": %q, "passthrough": "yes", "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.Feature),
		"revoked":               fmt.Sprintf(`{"name": %q, "token": %q, "revoke": %q, "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.RevokeEndpoint, fixture.Feature),
		"minting a key":         fmt.Sprintf(`{"name": %q, "token": %q, "keys": [{"url": %q, "field": %q}], "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.KeyEndpoint, fixture.KeyField, fixture.Feature),
		"key over plain HTTP":   fmt.Sprintf(`{"name": %q, "token": %q, "keys": [{"url": "http://%s%s", "field": %q}], "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.Host, fixture.KeyPath, fixture.KeyField, fixture.Feature),
		"key in a nested field": fmt.Sprintf(`{"name": %q, "token": %q, "keys": [{"url": %q, "field": "data.raw_key"}], "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.KeyEndpoint, fixture.Feature),
		"key without a field":   fmt.Sprintf(`{"name": %q, "token": %q, "keys": [{"url": %q}], "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.KeyEndpoint, fixture.Feature),
		"key with another key":  fmt.Sprintf(`{"name": %q, "token": %q, "keys": [{"url": %q, "field": %q, "extra": true}], "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.KeyEndpoint, fixture.KeyField, fixture.Feature),
		"revoked with a query":  fmt.Sprintf(`{"name": %q, "token": %q, "revoke": "%s?token=x", "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.RevokeEndpoint, fixture.Feature),
	}
	// Hand every sign-in to o3s and to the schema
	for name, entry := range entries {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			host := fmt.Sprintf(`{"name": %q, "ports": [%d], "secrets": [{"name": %q, "inject": [%q]}], "neededBy": {"run": ["user"]}}`, fixture.Host, fixture.Port, fixture.SignIn, fixture.HeaderSite)
			data := []byte(`{"stores": [], "hosts": [` + host + `], "oauth": [` + entry + `]}`)
			_ = os.WriteFile(filepath.Join(home, config.File), data, 0o600)
			_, o3sErr := config.Load(home)

			schemaErr := check(t, data)

			// Require both to agree on the sign-in
			if (o3sErr == nil) != (schemaErr == nil) {
				t.Errorf("o3s says %v, schema says %v", o3sErr, schemaErr)
			}
		})
	}
}

// The schema takes the cage's resources and the VM's size in the shapes the settings write, and turns away every other.
func TestTheSchemaAgreesOnResources(t *testing.T) {
	files := map[string]bool{
		fmt.Sprintf(`{"cpus": %d, "memory": %q}`, fixture.CageCPUs, fixture.CageMemory): true,
		`{"memory": "512MiB"}`: true,
		`{"cpus": 0}`:          false,
		`{"memory": "2G"}`:     false,
		`{"memory": "1.5GiB"}`: false,
		`{"swap": "2GiB"}`:     false,
	}
	// Check every entry as the cage's resources and as the VM's size
	for _, setting := range []string{"resources", "vm"} {
		// Check every entry in a file of its own
		for resources, want := range files {
			t.Run(setting+" "+resources, func(t *testing.T) {
				err := check(t, []byte(`{"stores": [], "hosts": [], "`+setting+`": `+resources+`}`))

				// Require the schema to take exactly the shapes the settings write
				if (err == nil) != want {
					t.Errorf("schema on %s %s = %v, want taken %v", setting, resources, err, want)
				}
			})
		}
	}
}

// The schema takes a key's fingerprint exactly where o3s does.
func TestTheSchemaAgreesOnFingerprints(t *testing.T) {
	prints := maps.Clone(malformedFingerprints)
	prints["a print as ssh-add lists it"] = fixture.Fingerprint
	prints["another print"] = fixture.OtherFingerprint
	// Hand every fingerprint to o3s and to the schema
	for name, fp := range prints {
		t.Run(name, func(t *testing.T) {
			data, _ := json.Marshal(map[string]any{"hosts": []any{}, "stores": []any{}, "keys": []any{map[string]any{"name": fixture.Key, "kind": "ssh", "fingerprint": fp, "namespaces": []string{fixture.Namespace}}}})
			_, o3sErr := config.Parse(data)

			schemaErr := check(t, data)

			// Require both to agree on the fingerprint
			if (o3sErr == nil) != (schemaErr == nil) {
				t.Errorf("o3s says %v, schema says %v", o3sErr, schemaErr)
			}
		})
	}
}

// Every pattern in the schema shows examples from the fixture set that fit it, which the docs print beside it.
func TestTheSchemaShowsAFittingExampleForEveryPattern(t *testing.T) {
	data, err := fs.ReadFile(schema.FS, schema.Settings)
	// Stop when the package lacks the schema
	if err != nil {
		t.Fatalf("Setup: read the shipped schema: %v", err)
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

// schemaCatches names the broken jobs the schema turns away as well as o3s, each rule it can tell from one job alone.
var schemaCatches = []string{
	"empty name", "uppercase name", "unknown from", "no project", "project without its host", "project as an address", "project that climbs out", "project with a clone's suffix", "apply on a pull request", "apply without plan approval", "empty approve", "unknown approve", "empty feature", "feature twice",
	"no plan steps", "empty plan step", "empty apply step", "no plan file", "plan file from the root",
	"plan file above the checkout", "dir from the root", "dir above the checkout", "dir with a closing slash", "dir as a dot", "no time", "time in words", "no processors", "memory in docker's form", "no memory",
	"no processes", "key without a name", "key named in upper case", "key that decrypts nothing",
	"key that decrypts from the root", "secret with a helper", "secret with an end", "secret in an unknown phase",
	"secret with an unknown site", "secret in lower case", "plain value in lower case", "plain value twice",
	"host with a broken name", "host without ports", "host on loopback", "provider host with a broken name", "provider host on loopback", "provider host twice", "return from the root", "return twice",
}

// The schema takes every job o3s takes, and turns away the broken jobs it can tell from one job alone, the rules of a
// pull request and of an apply among them.
func TestTheSchemaAgreesOnJobs(t *testing.T) {
	applyBinding, fileReturn := aPullRequestJob(), aPullRequestJob()
	applyBinding.Secrets[0].Phases = []string{config.ApplyPhase}
	fileReturn.Returns = []string{fixture.EncryptedState}
	plainValue := aPullRequestJob()
	plainValue.Plain = []string{fixture.PlainName}
	fromTheRoot := aJob()
	fromTheRoot.Dir = ""
	jobs := map[string]config.Job{
		"plan and apply on main": aJob(), "plan on a pull request": aPullRequestJob(), "steps in the checkout's root": fromTheRoot,
		"apply binding on a pull request": applyBinding, "file return on a pull request": fileReturn,
		"plain value on a pull request": plainValue,
	}
	// Break a job by each rule the schema holds as well
	for _, name := range schemaCatches {
		j := aJob()
		brokenJobs[name](&j)
		jobs[name] = j
	}
	// Hand every job to o3s and to the schema
	for name, j := range jobs {
		t.Run(name, func(t *testing.T) {
			var c config.Config
			_, o3sErr := c.SetJob(j)
			data, _ := json.Marshal(map[string]any{"stores": []any{}, "hosts": []any{}, "jobs": []any{j}})

			schemaErr := check(t, data)

			// Require both to agree on the job
			if (o3sErr == nil) != (schemaErr == nil) {
				t.Errorf("o3s says %v, schema says %v", o3sErr, schemaErr)
			}
		})
	}
}

// The schema and the project parser take exactly the same projects, so the shape of a job's project has one rule.
func TestTheSchemaAndTheParserAgreeOnProjects(t *testing.T) {
	owner, name := path.Dir(fixture.Repo), path.Base(fixture.Repo)
	projects := map[string]string{
		"project":                     fixture.Project,
		"project with a subgroup":     fixture.Project + "/" + name,
		"host with an underscore":     "_" + fixture.Project,
		"host with a leading dot":     "." + fixture.Project,
		"host with an empty label":    strings.Replace(fixture.Project, ".", "..", 1),
		"host with a closing dot":     fixture.Host + "./" + fixture.Repo,
		"name with a clone's suffix":  fixture.ClonedProject,
		"path that climbs out":        fixture.EscapingProject,
		"name that starts with a dot": fixture.Host + "/" + owner + "/." + name,
	}
	// Hand each project to the schema and to the parser
	for label, p := range projects {
		t.Run(label, func(t *testing.T) {
			j := aJob()
			j.Project = p
			data, _ := json.Marshal(map[string]any{"stores": []any{}, "hosts": []any{}, "jobs": []any{j}})
			r, parseErr := project.Parse(p)

			schemaErr := check(t, data)

			parsed := parseErr == nil && r.Short() == p
			// Require both to agree on the project
			if parsed != (schemaErr == nil) {
				t.Errorf("project %q: parser takes it %v, schema says %v", p, parsed, schemaErr)
			}
		})
	}
}

// The schema and o3s each take a binding that names who needs it in each phase, and turn away one that names no
// phase, lists a phase empty, lists a reason twice or names an unknown phase.
func TestTheSchemaAgreesOnBindingNeeds(t *testing.T) {
	needs := map[string]any{
		"left out":      nil,
		"build":         map[string]any{"build": []string{"user"}},
		"run":           map[string]any{"run": []string{tool}},
		"both":          map[string]any{"build": []string{tool}, "run": []string{"user"}},
		"no phase":      map[string]any{},
		"listed empty":  map[string]any{"build": []string{}},
		"listed twice":  map[string]any{"build": []string{"user", "user"}},
		"empty reason":  map[string]any{"run": []string{""}},
		"unknown phase": map[string]any{"deploy": []string{"user"}},
	}
	// Hand every binding to o3s and to the schema
	for name, need := range needs {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			binding := map[string]any{"name": fixture.Secret}
			// Carry who the binding names
			if need != nil {
				binding["neededBy"] = need
			}
			host := map[string]any{"name": fixture.Host, "ports": []int{fixture.Port}, "secrets": []any{binding}, "neededBy": map[string]any{"build": []string{"user"}, "run": []string{"user"}}}
			data, _ := json.Marshal(map[string]any{"stores": []any{}, "hosts": []any{host}})
			_ = os.WriteFile(filepath.Join(home, config.File), data, 0o600)
			_, o3sErr := config.Load(home)

			schemaErr := check(t, data)

			// Require both to agree on the binding
			if (o3sErr == nil) != (schemaErr == nil) {
				t.Errorf("o3s says %v, schema says %v", o3sErr, schemaErr)
			}
		})
	}
}

// Saving writes who needs a binding in the build, and leaves out the user's run, which a binding serves by default.
func TestSaveLeavesTheUsersRunOut(t *testing.T) {
	home := t.TempDir()
	c := config.New()
	_, _ = c.Allow(config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}})
	_, _ = c.Allow(config.Change{Name: fixture.OtherHost, Secrets: []config.Binding{{Name: fixture.Secret}}, Phase: config.Build})
	c.Hosts[slices.IndexFunc(c.Hosts, func(h config.Host) bool { return h.Name == fixture.Host })].Secrets[0].NeededBy = &config.NeededBy{Run: []string{"user"}}
	// Stop when the file stays unwritten
	if err := c.Save(home); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	got, err := config.Load(home)

	// Stop when the file fails to read
	if err != nil {
		t.Fatalf("Load = %v", err)
	}
	want := map[string]*config.NeededBy{fixture.Host: nil, fixture.OtherHost: {Build: []string{"user"}}}
	have := map[string]*config.NeededBy{}
	// Read who needs each host's binding
	for _, h := range got.Hosts {
		// Read a host that binds a secret
		if len(h.Secrets) > 0 {
			have[h.Name] = h.Secrets[0].NeededBy
		}
	}
	// Require the build named and the user's run left out
	if diff := cmp.Diff(want, have); diff != "" {
		t.Errorf("neededBy (-want +got):\n%s", diff)
	}
}
