package registry_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/registry"
)

// snapshotPath is the path below which the test's page serves its snapshot of the stores.
const snapshotPath = "/stores/"

// aSnapshot serves a snapshot of the stores that holds the collection given for a store at the path the site writes
// it to, the store's full name below the snapshot with its slashes kept, and hands back the snapshot's address.
func aSnapshot(t *testing.T, store, collection string) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+snapshotPath+store+"/devcontainer-collection.json", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, collection)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL + snapshotPath
}

// A store's features come from the page's snapshot of its collection, in id order, where the build names one. The
// snapshot keeps a store with a group on its registry's host under the store's full name, its slashes kept.
func TestCollectionReadsTheSnapshotThePageServes(t *testing.T) {
	collection := fmt.Sprintf(`{"features": [{"id": %q}, {"id": %q}]}`, fixture.Feature, fixture.OtherFeature)
	t.Setenv(registry.SnapshotEnv, aSnapshot(t, fixture.NestedStore, collection))

	got, err := registry.Collection(t.Context(), fixture.NestedStore)

	// Stop when the collection fails to read
	if err != nil {
		t.Fatalf("Collection(%s) = %v", fixture.NestedStore, err)
	}
	// Report features that differ from the snapshot's
	if diff := cmp.Diff([]registry.Feature{{ID: fixture.OtherFeature}, {ID: fixture.Feature}}, got); diff != "" {
		t.Errorf("Collection(%s) mismatch (-want +got):\n%s", fixture.NestedStore, diff)
	}
}

// A store the page's snapshot lacks names the snapshot as what holds it out of the menu.
func TestCollectionNamesAStoreTheSnapshotLacks(t *testing.T) {
	t.Setenv(registry.SnapshotEnv, aSnapshot(t, fixture.Store, `{"features": []}`))

	_, err := registry.Collection(t.Context(), fixture.AbsentStore)

	// Require the store named as one outside the snapshot
	if !errors.Is(err, registry.ErrNoSnapshot) {
		t.Errorf("Collection(%s) = %v, want %v", fixture.AbsentStore, err, registry.ErrNoSnapshot)
	}
}

// A store named without its registry's host reads from the snapshot under its name as written, as the site keeps it.
func TestCollectionReadsAShortStoreUnderItsNameAsWritten(t *testing.T) {
	collection := fmt.Sprintf(`{"features": [{"id": %q}]}`, fixture.Feature)
	t.Setenv(registry.SnapshotEnv, aSnapshot(t, fixture.ShortStore, collection))

	got, err := registry.Collection(t.Context(), fixture.ShortStore)

	// Require the store's features from the path that keeps its name
	if diff := cmp.Diff([]registry.Feature{{ID: fixture.Feature}}, got); err != nil || diff != "" {
		t.Errorf("Collection(%s) = %v, mismatch (-want +got):\n%s", fixture.ShortStore, err, diff)
	}
}

// A store whose name steps up out of its path stays out of the snapshot, so a read keeps below the snapshot's address.
func TestCollectionTurnsAwayAStoreThatStepsUp(t *testing.T) {
	t.Setenv(registry.SnapshotEnv, aSnapshot(t, fixture.Store, `{"features": []}`))
	store := fixture.Store + "/../" + fixture.Feature

	_, err := registry.Collection(t.Context(), store)

	// Require the store turned away
	if err == nil {
		t.Errorf("Collection(%s) = nil, want the name turned away", store)
	}
}
