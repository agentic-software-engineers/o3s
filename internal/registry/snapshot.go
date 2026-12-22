package registry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/google/go-containerregistry/pkg/name"
)

// SnapshotEnv names the address of the snapshot of the stores' collections a page serves, which the menu in the
// browser reads in place of each store's registry.
const SnapshotEnv = "O3S_STORE_SNAPSHOT"

// ErrNoSnapshot marks a store the page's snapshot of the stores lacks.
var ErrNoSnapshot = errors.New("stays outside the page's snapshot of the stores")

// snapshotFile is the file that holds a store's collection in the snapshot, below the store's own path.
const snapshotFile = "devcontainer-collection.json"

// snapshot reads a store's collection from the snapshot at an address, which holds each store's collection as the
// store publishes it, below the store's name as the home writes it, and hands back its features in id order.
func snapshot(ctx context.Context, base, store string) ([]Feature, error) {
	// Hand back a store that names no valid reference, whose path parts then hold no step up
	if _, err := name.NewRepository(store); err != nil {
		return nil, err
	}
	at, err := url.JoinPath(base, store, snapshotFile) //nolint:gosec // a valid reference holds no step up
	// Hand back a snapshot address that fails to parse
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at, http.NoBody) //nolint:gosec // the page's loader names the snapshot's address
	// Hand back a request that fails to form
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req) //nolint:gosec // the page's loader names the snapshot's address
	// Name a snapshot out of reach
	if err != nil {
		return nil, fmt.Errorf("%w (%w)", ErrOutOfReach, err)
	}
	defer res.Body.Close()
	// Name a store the snapshot lacks, and any other answer by its status
	switch {
	case res.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("%s %w", store, ErrNoSnapshot)
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w (%s)", ErrOutOfReach, http.StatusText(res.StatusCode))
	}
	return decode(res.Body)
}
