package menu

import (
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// reviewOfAdding walks the project view to the review of adding repositories.
func reviewOfAdding(t *testing.T, h Home, repos string) Question {
	t.Helper()
	asked, _ := walk(t, h, []string{"project"}, []string{"Projects", add}, []string{repos}, []string{yes})
	return asked[3]
}

// The review of a clone over SSH names a host that no key the home binds logs in to, and the tab that binds one.
func TestAddingAProjectNamesTheKeyItLacks(t *testing.T) {
	got := reviewOfAdding(t, aHome, fixture.Repo+" "+fixture.NestedRepo+" https://"+fixture.Host+"/"+fixture.Repo)

	want := []Row{
		{Label: "Repositories", Value: fixture.Repo + ", " + fixture.NestedRepo + ", https://" + fixture.Host + "/" + fixture.Repo, Edit: "repos"},
		{Label: "Opens", Value: "github.com:" + strconv.Itoa(fixture.OtherPort)},
		{Label: "Key", Value: "no key bound for github.com, bind one in Keys"},
		{Label: "Key", Value: "no key bound for " + fixture.Host + ", bind one in Keys"},
	}
	// Report rows that differ
	if diff := cmp.Diff(want, got.Rows); diff != "" {
		t.Errorf("rows (-want +got):\n%s", diff)
	}
}

// The review of a clone over SSH a bound key logs in to names no missing key.
func TestAddingAProjectABoundKeyClonesNamesNoKey(t *testing.T) {
	h := aHome
	h.Keys = []BoundKey{{Key: config.Key{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{"github.com"}}}}

	got := reviewOfAdding(t, h, fixture.Repo)

	// Report a row that names a missing key
	for _, r := range got.Rows {
		// Report the key row
		if r.Label == "Key" {
			t.Errorf("rows = %v, want no key row", got.Rows)
		}
	}
}
