package home_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
)

// paths lists where each change writes.
func paths(changes []home.FileChange) []string {
	var out []string
	// Take every change's path, marked new where the home lacks the file
	for _, c := range changes {
		mark := "~ "
		// Mark a file the home lacks
		if c.New {
			mark = "+ "
		}
		out = append(out, mark+c.Path)
	}
	return out
}

// A home o3s has just written holds the stack the binary ships.
func TestRefreshFindsNothingInANewHome(t *testing.T) {
	dir := anInitializedHome(t)

	got, err := home.Refresh(dir)

	// Require a new home to match the binary
	if err != nil || len(got) != 0 {
		t.Errorf("Refresh() = %v, %v, want no change", paths(got), err)
	}
}

// A generated file the user edited or lost comes back from the binary.
func TestRefreshBringsBackEditedAndLostFiles(t *testing.T) {
	dir := anInitializedHome(t)
	compose := filepath.Join(dir, ".devcontainer", "compose.yaml")
	// Stop when the edit fails
	if err := os.WriteFile(compose, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the schema stays in place
	if err := os.Remove(filepath.Join(dir, ".devcontainer", "o3s.schema.json")); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	got, err := home.Refresh(dir)

	// Stop when the refresh fails
	if err != nil {
		t.Fatalf("Refresh() = %v", err)
	}
	// Require both files named with what happens to them
	if diff := cmp.Diff([]string{"~ compose.yaml", "+ o3s.schema.json"}, paths(got)); diff != "" {
		t.Errorf("Refresh() (-want +got):\n%s", diff)
	}
	// Stop when the files fail to write
	if err := home.Write(dir, got); err != nil {
		t.Fatalf("Write() = %v", err)
	}
	again, err := home.Refresh(dir)
	// Require the home to match the binary once written
	if err != nil || len(again) != 0 {
		t.Errorf("Refresh() after Write = %v, %v, want no change", paths(again), err)
	}
}

// A refresh keeps the home's features, env and order, and brings the trust feature in first where the home lacks it.
func TestRefreshKeepsTheHomesFeaturesEnvAndOrder(t *testing.T) {
	dir := anInitializedHome(t)
	config := filepath.Join(dir, ".devcontainer", "devcontainer.json")
	data, err := os.ReadFile(config)
	// Stop when the config fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	tool := fixture.Store + "/" + fixture.Feature
	features := fmt.Sprintf("{\n        // The tool\n        %q: {}\n    }", tool+":"+fixture.Major)
	edited := regexp.MustCompile(`"features": \{(?:[^{}]|\{[^{}]*\})*\}`).ReplaceAllLiteralString(string(data), `"features": `+features)
	edited = regexp.MustCompile(`"overrideFeatureInstallOrder": \[[^\]]*\]`).ReplaceAllLiteralString(edited, fmt.Sprintf("\"overrideFeatureInstallOrder\": [%q]", tool))
	edited = strings.Replace(edited, `"name": "o3s"`, `"name": "edited"`, 1)
	edited = strings.Replace(edited, "\n}", ",\n    // The env\n    \"containerEnv\": {\"EXAMPLE_MODE\": \"strict\"}\n}", 1)
	// Stop when the edit fails
	if err := os.WriteFile(config, []byte(edited), 0o600); err != nil { //nolint:gosec // the test writes inside its own temp home
		t.Fatalf("Setup: %v", err)
	}

	got, err := home.Refresh(dir)
	// Stop when the refresh fails
	if err != nil {
		t.Fatalf("Refresh() = %v", err)
	}
	// Stop when the files fail to write
	if err := home.Write(dir, got); err != nil {
		t.Fatalf("Write() = %v", err)
	}

	written, err := os.ReadFile(config)
	// Stop when the config fails to read
	if err != nil {
		t.Fatalf("ReadFile() = %v", err)
	}
	c := readConfig(t, slices.Clone(written))
	want := map[string]any{tool + ":" + fixture.Major: map[string]any{}, devcontainer.Trust: map[string]any{}}
	// Require the binary's name back
	if c["name"] != "o3s" {
		t.Errorf("config name = %v, want o3s", c["name"])
	}
	// Require the home's features beside the trust feature
	if diff := cmp.Diff(want, c["features"]); diff != "" {
		t.Errorf("features (-want +got):\n%s", diff)
	}
	// Require the home's env as it was
	if diff := cmp.Diff(map[string]any{"EXAMPLE_MODE": "strict"}, c["containerEnv"]); diff != "" {
		t.Errorf("containerEnv (-want +got):\n%s", diff)
	}
	// Require the home's order behind the trust feature
	if diff := cmp.Diff([]any{devcontainer.Trust, tool}, c["overrideFeatureInstallOrder"]); diff != "" {
		t.Errorf("overrideFeatureInstallOrder (-want +got):\n%s", diff)
	}
	// Require the comment the home gave its env
	if !strings.Contains(string(written), "// The env") {
		t.Errorf("config lacks the home's comment:\n%s", written)
	}
}

// A binary that carries the home's cage pin leaves the cage in place, and one that carries a newer pin names the
// cage's move.
func TestImagesNamesTheCageAPinMoves(t *testing.T) {
	aRelease(t, fixture.Version, nil)
	aCage(t, fixture.CageVersion, fixture.CageDigest)
	dir := anInitializedHome(t)

	same, err := home.Images(dir)
	// Stop when the images fail to read
	if err != nil {
		t.Fatalf("Images() = %v", err)
	}
	aCage(t, fixture.NewerCageVersion, fixture.NewerCageDigest)
	moved, err := home.Images(dir)

	// Stop when the images fail to read
	if err != nil {
		t.Fatalf("Images() = %v", err)
	}
	// Require the pin that wrote the home to leave it unchanged
	if len(same) != 0 {
		t.Errorf("Images() at the same pin = %v, want none", same)
	}
	want := []home.ImageChange{{Name: "o3s-cage", Old: fixture.CageVersion, New: fixture.NewerCageVersion}}
	// Require the cage moved to the new pin
	if diff := cmp.Diff(want, moved); diff != "" {
		t.Errorf("Images() (-want +got):\n%s", diff)
	}
}
