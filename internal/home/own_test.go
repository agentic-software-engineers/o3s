package home_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
)

// What belongs to the home reads back as the home writes it, each feature with its tag and its options, the env, the
// install order and the secrets, and the part the binary ships stays out.
func TestReadOwnTakesTheHomesPartOfTheConfig(t *testing.T) {
	dir := anInitializedHome(t)
	dc, err := devcontainer.Load(dir)
	// Stop when the config fails to read
	if err != nil {
		t.Fatalf("Setup: Load() = %v", err)
	}
	pkg := fixture.Store + "/" + fixture.Feature
	dc.SetFeature(pkg, pkg+":"+fixture.Major, map[string]any{fixture.Toggle: true})
	dc.SetEnv("EXAMPLE_MODE", fixture.ChoiceValue)
	dc.SetInstallOrder([]string{pkg})
	dc.SetSecret(fixture.Secret, devcontainer.Secret{DocumentationURL: fixture.TokenSettings})
	// Stop when the config stays unwritten
	if err := dc.Save(dir); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}

	own, err := home.ReadOwn(dir)
	// Stop when the read fails
	if err != nil {
		t.Fatalf("ReadOwn() = %v", err)
	}

	got, err := json.Marshal(own)
	want := `{"features":{"` + pkg + `:` + fixture.Major + `":{"` + fixture.Toggle + `":true}},"containerEnv":{"EXAMPLE_MODE":"` + fixture.ChoiceValue + `"},"overrideFeatureInstallOrder":["` + pkg + `"],"secrets":{"` + fixture.Secret + `":{"documentationUrl":"` + fixture.TokenSettings + `"}}}`
	// Require the home's part and nothing else
	if err != nil || string(got) != want {
		t.Errorf("ReadOwn() = %s, %v\nwant %s", got, err, want)
	}
	// Require the variable by its name
	if names := own.EnvNames(); !slices.Equal(names, []string{"EXAMPLE_MODE"}) {
		t.Errorf("EnvNames() = %v, want EXAMPLE_MODE", names)
	}
}
