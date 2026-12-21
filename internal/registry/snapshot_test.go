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

// aSnapshot serves a snapshot of the stores that holds the collection given for fixture.Store, as a page serves the
// one the site writes, and hands back its address.
func aSnapshot(t *testing.T, collection string) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+snapshotPath+fixture.Store+"/devcontainer-collection.json", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, collection)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL + snapshotPath
}

// A store's features come from the page's snapshot of its collection, in id order, where the build names one.
func TestCollectionReadsTheSnapshotThePageServes(t *testing.T) {
	collection := fmt.Sprintf(`{"features": [{"id": %q}, {"id": %q}]}`, fixture.Feature, fixture.OtherFeature)
	t.Setenv(registry.SnapshotEnv, aSnapshot(t, collection))

	got, err := registry.Collection(t.Context(), fixture.Store)

	// Stop when the collection fails to read
	if err != nil {
		t.Fatalf("Collection(%s) = %v", fixture.Store, err)
	}
	// Report features that differ from the snapshot's
	if diff := cmp.Diff([]registry.Feature{{ID: fixture.OtherFeature}, {ID: fixture.Feature}}, got); diff != "" {
		t.Errorf("Collection(%s) mismatch (-want +got):\n%s", fixture.Store, diff)
	}
}

// A store the page's snapshot lacks names the snapshot as what holds it out of the menu.
func TestCollectionNamesAStoreTheSnapshotLacks(t *testing.T) {
	t.Setenv(registry.SnapshotEnv, aSnapshot(t, `{"features": []}`))

	_, err := registry.Collection(t.Context(), fixture.AbsentStore)

	// Require the store named as one outside the snapshot
	if !errors.Is(err, registry.ErrNoSnapshot) {
		t.Errorf("Collection(%s) = %v, want %v", fixture.AbsentStore, err, registry.ErrNoSnapshot)
	}
}
