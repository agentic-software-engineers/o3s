package registry_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-containerregistry/pkg/v1/static"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/registry/registrytest"
)

// aRegistry hands a test an in-memory registry that lives as long as the test.
func aRegistry(t *testing.T) *registrytest.Registry {
	t.Helper()
	r, err := registrytest.New()
	// Stop when the registry fails to come up
	if err != nil {
		t.Fatalf("Setup: registrytest.New() = %v", err)
	}
	t.Cleanup(r.Close)
	return r
}

// A store's collection yields its features in id order.
func TestCollectionReadsTheFeaturesInOrder(t *testing.T) {
	r := aRegistry(t)
	// Stop when the store fails to publish
	if err := r.Push("features", fixture.Feature, fixture.OtherFeature); err != nil {
		t.Fatalf("Setup: Push(features) = %v", err)
	}

	got, err := registry.Collection(t.Context(), r.Host+"/features")

	// Stop when the collection fails to read
	if err != nil {
		t.Fatalf("Collection(features) = %v", err)
	}
	// Report features that differ from the published ones
	if diff := cmp.Diff([]registry.Feature{{ID: fixture.OtherFeature}, {ID: fixture.Feature}}, got); diff != "" {
		t.Errorf("Collection(features) mismatch (-want +got):\n%s", diff)
	}
}

// A feature brings its version, its options, what o3s sets up for it, and what its jobs reach and use.
func TestCollectionReadsWhatAFeatureNeeds(t *testing.T) {
	r := aRegistry(t)
	// Stop when the store fails to publish
	if err := r.PushFeatures("features", aTool); err != nil {
		t.Fatalf("Setup: PushFeatures(features) = %v", err)
	}

	got, err := registry.Collection(t.Context(), r.Host+"/features")

	// Stop when the collection fails to read
	if err != nil {
		t.Fatalf("Collection(features) = %v", err)
	}
	want := []registry.Feature{{
		ID:      fixture.Feature,
		Version: fixture.Version,
		Options: []registry.Option{
			{Name: "channel", Type: "string", Default: "stable", Enum: []string{"stable", "beta"}},
			{Name: "debug", Type: "boolean", Default: "false", Description: "Log every step"},
			{Name: "stateDir", Type: "string"},
			{Name: "version", Type: "string", Default: fixture.FloatingTag, Proposals: []string{fixture.FloatingTag, "lts"}, Description: "Which release to install"},
		},
		Hosts: []registry.Host{
			{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}, Methods: []string{fixture.Method}, Paths: []string{fixture.PathGlob}, Helper: []string{fixture.Helper}}}},
			{Name: fixture.OtherHost, Ports: []int{fixture.Port}, Build: true},
		},
		Env:      []registry.Env{{Name: "EXAMPLE_HOME", Value: "${stateDir}"}},
		JobHosts: []registry.Host{{Name: fixture.Subdomain, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}}}}},
		Keys:     []registry.Key{{Name: fixture.AgeKey, Kind: fixture.KeyKind}},
		OAuth:    []registry.OAuth{{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Revoke: fixture.RevokeEndpoint, Keys: []config.KeyEndpoint{{URL: fixture.KeyEndpoint, Field: fixture.KeyField}}}, {Name: fixture.VerifiedSignIn, Token: fixture.TokenEndpoint, Standins: new(false)}},
		Rights:   []config.RightsSpec{{Name: fixture.Secret, Need: []string{fixture.Right}, Read: fixture.RightsRead, Header: fixture.RightsHeader, Link: fixture.TokenSettings}},
	}}
	// Report metadata that differs from the published one
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Collection(features) mismatch (-want +got):\n%s", diff)
	}
}

// aTool is the metadata of a feature that needs a host with a secret while it runs and another while it builds, sets
// env from its state dir, names a host its jobs reach and a key they use, and signs in at a token endpoint.
var aTool = fmt.Sprintf(`{
  "id": %q,
  "version": %q,
  "options": {
    "version": {"type": "string", "proposals": [%q, "lts"], "default": %q, "description": "Which release to install"},
    "channel": {"type": "string", "enum": ["stable", "beta"], "default": "stable"},
    "debug": {"type": "boolean", "default": false, "description": "Log every step"},
    "stateDir": {"type": "string", "default": ""}
  },
  "customizations": {
    "vscode": {"extensions": ["example.tool"]},
    "o3s": {
      "build": [{"name": %q, "ports": [%d], "description": "Releases"}],
      "run": [{"name": %q, "ports": [%d], "secrets": [{"name": %q, "inject": [%q], "methods": [%q], "paths": [%q], "helper": [%q]}], "description": "API"}],
      "env": [{"name": "EXAMPLE_HOME", "value": "${stateDir}", "description": "Where the tool keeps its data"}],
      "job": [{"name": %q, "ports": [%d], "secrets": [{"name": %q, "inject": [%q]}], "description": "API its jobs change"}],
      "keys": [{"name": %q, "kind": %q}],
      "oauth": [{"name": %q, "token": %q, "revoke": %q, "keys": [{"url": %q, "field": %q}], "description": "Sign-in"}, {"name": %q, "token": %q, "standins": false, "description": "Sign-in that checks its tokens"}],
      "rights": [{"name": %q, "need": [%q], "read": %q, "header": %q, "link": %q}]
    }
  }
}`, fixture.Feature, fixture.Version, fixture.FloatingTag, fixture.FloatingTag, fixture.OtherHost, fixture.Port, fixture.Host, fixture.Port, fixture.Secret, fixture.HeaderSite, fixture.Method, fixture.PathGlob, fixture.Helper,
	fixture.Subdomain, fixture.Port, fixture.Secret, fixture.HeaderSite, fixture.AgeKey, fixture.KeyKind,
	fixture.SignIn, fixture.TokenEndpoint, fixture.RevokeEndpoint, fixture.KeyEndpoint, fixture.KeyField, fixture.VerifiedSignIn, fixture.TokenEndpoint,
	fixture.Secret, fixture.Right, fixture.RightsRead, fixture.RightsHeader, fixture.TokenSettings)

// A feature names the features it installs after, both those it depends on and those it follows, once each and
// stripped of their tags.
func TestCollectionReadsWhatAFeatureInstallsAfter(t *testing.T) {
	r := aRegistry(t)
	store := r.Host + "/features"
	after := fmt.Sprintf(`{
  "id": %q,
  "version": %q,
  "dependsOn": {"%s/%s:%s": {}},
  "installsAfter": [%q, "%s/%s"]
}`, fixture.Feature, fixture.Version, store, fixture.OtherFeature, fixture.Major, store+"/"+fixture.ThirdFeature, store, fixture.OtherFeature)
	// Stop when the store fails to publish
	if err := r.PushFeatures("features", after); err != nil {
		t.Fatalf("Setup: PushFeatures(features) = %v", err)
	}

	got, err := registry.Collection(t.Context(), store)

	// Stop when the collection fails to read
	if err != nil {
		t.Fatalf("Collection(features) = %v", err)
	}
	want := []string{store + "/" + fixture.ThirdFeature, store + "/" + fixture.OtherFeature}
	// Report a feature whose followed features differ from the expected ones
	if len(got) != 1 || !cmp.Equal(want, got[0].After) {
		t.Errorf("Collection(features) After = %v, want %v", got, want)
	}
}

// A store the registry lacks is turned away.
func TestCollectionTurnsAwayAnAbsentStore(t *testing.T) {
	r := aRegistry(t)

	_, err := registry.Collection(t.Context(), r.Host+"/absent")

	// Require an error for an empty store
	if err == nil {
		t.Errorf("Collection(absent) = nil, want an error")
	}
}

// An artifact that lacks a collection layer is named as a missing store.
func TestCollectionTurnsAwayAnArtifactWithoutACollection(t *testing.T) {
	r := aRegistry(t)
	// Stop when the artifact fails to publish
	if err := r.PushLayer("image", static.NewLayer([]byte("{}"), types.OCILayer)); err != nil {
		t.Fatalf("Setup: PushLayer(image) = %v", err)
	}

	_, err := registry.Collection(t.Context(), r.Host+"/image")

	// Require the error that names a missing collection
	if !errors.Is(err, registry.ErrNoCollection) {
		t.Errorf("Collection(image) = %v, want ErrNoCollection", err)
	}
}

// A registry that stays silent past the read's wait is named out of reach.
func TestCollectionNamesASilentRegistryOutOfReach(t *testing.T) {
	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(silent.Close)
	t.Cleanup(registry.SetReadWait(100 * time.Millisecond))

	_, err := registry.Collection(t.Context(), strings.TrimPrefix(silent.URL, "http://")+"/features")

	// Require the error that names a registry out of reach
	if !errors.Is(err, registry.ErrOutOfReach) {
		t.Errorf("Collection(features) = %v, want ErrOutOfReach", err)
	}
}

// A host a feature needs while it builds opens the build, and one it needs while it runs opens the run.
func TestHostChangeOpensItsPhase(t *testing.T) {
	got := []config.Phase{
		registry.Host{Name: fixture.Host, Build: true}.Change().Phase,
		registry.Host{Name: fixture.Host}.Change().Phase,
	}

	// Require the build host on the build and the run host on the run
	if diff := cmp.Diff([]config.Phase{config.Build, config.Run}, got); diff != "" {
		t.Errorf("phases (-want +got):\n%s", diff)
	}
}

// A secret a feature declares on its build list serves the build alone, and one on its run list serves the run alone.
func TestHostChangeBindsItsSecretsInItsPhase(t *testing.T) {
	var c config.Config
	secrets := []config.Binding{{Name: fixture.Secret}}
	build := registry.Host{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: secrets, Build: true}
	run := registry.Host{Name: fixture.OtherHost, Ports: []int{fixture.Port}, Secrets: secrets}
	// Open each host as the feature needs it
	for _, h := range []registry.Host{build, run} {
		// Stop when a host is turned away
		if err := c.Need(fixture.Feature, h.Change()); err != nil {
			t.Fatalf("Setup: Need(%s) = %v", h.Name, err)
		}
	}

	got := map[string][2]bool{}
	// Ask each host's binding about each phase
	for _, h := range c.Hosts {
		got[h.Name] = [2]bool{h.Secrets[0].Serves(config.Build), h.Secrets[0].Serves(config.Run)}
	}

	want := map[string][2]bool{fixture.Host: {true, false}, fixture.OtherHost: {false, true}}
	// Require each binding in its own list's phase alone
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("binding serves build, run (-want +got):\n%s", diff)
	}
}
