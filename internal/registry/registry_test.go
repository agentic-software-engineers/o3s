package registry_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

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

// A feature brings its version, its options and what o3s sets up for it.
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
			{Name: fixture.Host, Ports: []int{fixture.Port}, Secret: fixture.Secret, Inject: []string{"header"}},
			{Name: fixture.OtherHost, Ports: []int{fixture.Port}, Build: true},
		},
		Env: []registry.Env{{Name: "EXAMPLE_HOME", Value: "${stateDir}"}},
	}}
	// Report metadata that differs from the published one
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Collection(features) mismatch (-want +got):\n%s", diff)
	}
}

// aTool is the metadata of a feature that needs a host with a secret while it runs and another while it builds, and
// sets env from its state dir.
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
      "run": [{"name": %q, "ports": [%d], "secret": %q, "inject": ["header"], "description": "API"}],
      "env": [{"name": "EXAMPLE_HOME", "value": "${stateDir}", "description": "Where the tool keeps its data"}]
    }
  }
}`, fixture.Feature, fixture.Version, fixture.FloatingTag, fixture.FloatingTag, fixture.OtherHost, fixture.Port, fixture.Host, fixture.Port, fixture.Secret)

// A feature's hosts list reads as the hosts it needs while it runs.
func TestCollectionReadsHostsAsTheRunList(t *testing.T) {
	r := aRegistry(t)
	// Stop when the store fails to publish
	if err := r.PushFeatures("features", legacy); err != nil {
		t.Fatalf("Setup: PushFeatures(features) = %v", err)
	}

	got, err := registry.Collection(t.Context(), r.Host+"/features")

	// Stop when the collection fails to read
	if err != nil {
		t.Fatalf("Collection(features) = %v", err)
	}
	want := []registry.Feature{{
		ID:    fixture.Feature,
		Hosts: []registry.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, Secret: fixture.Secret, Inject: []string{"header"}}},
	}}
	// Report hosts that differ from the run list
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Collection(features) mismatch (-want +got):\n%s", diff)
	}
}

// legacy is the metadata of a feature that names its run hosts in the run list's earlier name.
var legacy = fmt.Sprintf(`{
  "id": %q,
  "customizations": {"o3s": {"hosts": [{"name": %q, "ports": [%d], "secret": %q, "inject": ["header"], "description": "API"}]}}
}`, fixture.Feature, fixture.Host, fixture.Port, fixture.Secret)

// A feature that names its run hosts in both the run and the hosts list is turned away by its id.
func TestCollectionTurnsAwayRunAndHostsTogether(t *testing.T) {
	r := aRegistry(t)
	both := fmt.Sprintf(`{
  "id": %q,
  "customizations": {"o3s": {"hosts": [{"name": %q, "ports": [%d]}], "run": [{"name": %q, "ports": [%d]}]}}
}`, fixture.Feature, fixture.Host, fixture.Port, fixture.OtherHost, fixture.Port)
	// Stop when the store fails to publish
	if err := r.PushFeatures("features", both); err != nil {
		t.Fatalf("Setup: PushFeatures(features) = %v", err)
	}

	_, err := registry.Collection(t.Context(), r.Host+"/features")

	// Require an error that names the feature
	if err == nil || !strings.Contains(err.Error(), fixture.Feature) {
		t.Errorf("Collection(features) = %v, want an error naming %s", err, fixture.Feature)
	}
}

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
