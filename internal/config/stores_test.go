package config_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
)

// docsStores is the file that names a new home's stores for the docs site, which snapshots each store's collection.
var docsStores = filepath.Join("..", "..", "docs", "stores.json")

// The docs name the stores a new home starts with, in the order the home lists them, so the site reads them from one
// place.
func TestTheDocsNameTheDefaultStores(t *testing.T) {
	var want struct {
		Stores []string `json:"stores"`
	}
	// List the stores a new home starts with, in its order
	for _, s := range config.New().Stores {
		want.Stores = append(want.Stores, s.ID)
	}
	b, _ := json.MarshalIndent(want, "", "  ")
	wantFile := string(b) + "\n"

	got, err := os.ReadFile(docsStores)

	// Require the file to hold exactly the default stores
	if err != nil || string(got) != wantFile {
		t.Errorf("%s = %q, %v, want\n%s", docsStores, got, err, wantFile)
	}
}
