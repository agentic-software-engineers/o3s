package access_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// Every feature the cage was built with names what it widens, each mount in the one form docker's --mount takes, and and
// a feature that widens nothing stays out. The home's own devcontainer.json, the last entry, and the image below the
// features, the entry without an id before it, widen the cage under names of their own.
func TestWideningsListsWhatEachFeatureWidens(t *testing.T) {
	first, second, third := fixture.Store+"/"+fixture.Feature+":1", fixture.Store+"/"+fixture.OtherFeature, fixture.Store+"/"+fixture.ThirdFeature
	metadata := `[
		{"capAdd": ["` + fixture.Capability + `"]},
		{"id": "` + first + `", "privileged": true, "mounts": [{"source": "example-data", "target": "/var/lib/example", "type": "volume"}, "` + fixture.VolumeMount + `"]},
		{"id": "` + second + `", "capAdd": ["` + fixture.Capability + `"], "securityOpt": ["` + fixture.SecurityOption + `"]},
		{"id": "` + third + `", "privileged": false, "init": true},
		{"remoteUser": "ubuntu", "privileged": true}
	]`

	got, err := access.Widenings(metadata)

	want := []access.Widening{
		{Feature: access.Image, CapAdd: []string{fixture.Capability}},
		{Feature: first, Privileged: true, Mounts: []string{fixture.VolumeMount, fixture.VolumeMount}},
		{Feature: second, CapAdd: []string{fixture.Capability}, SecurityOpt: []string{fixture.SecurityOption}},
		{Feature: access.Home, Privileged: true},
	}
	// Require everything that widens the cage, in the order it was built
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Widenings() = %v (-want +got):\n%s", err, diff)
	}
}

// A cage whose features widen nothing has an empty list, and metadata in another shape fails, so a cage o3s knows
// nothing of never reads as one free of widening.
func TestWideningsTellsNoneApartFromUnread(t *testing.T) {
	none, err := access.Widenings(`[{"id": "` + fixture.Store + "/" + fixture.Feature + `"}]`)
	// Require an empty list
	if err != nil || none == nil || len(none) > 0 {
		t.Errorf("Widenings() of a plain feature = %#v, %v, want an empty list", none, err)
	}
	// Require a failure for each metadata that says nothing of the features
	for _, metadata := range []string{"", "{}", "null", `[{"id": "tool", "mounts": [1]}]`} {
		// Require the failure named
		if got, err := access.Widenings(metadata); err == nil {
			t.Errorf("Widenings(%q) = %#v, want an error", metadata, got)
		}
	}
}
