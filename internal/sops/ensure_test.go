package sops

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// release serves a binary for as long as the test runs, with an empty data folder, and hands back its address.
func release(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(fixture.Message))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	return srv.URL + "/" + Asset(Version(), "linux", "amd64")
}

// checksum is the SHA-256 checksum of a text.
func checksum(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

// The binary lands in the data folder once it matches the pinned checksum.
func TestEnsureDownloadsTheBinaryThatMatches(t *testing.T) {
	url := release(t)

	b, err := ensure(t.Context(), url, checksum(fixture.Message))

	got, _ := os.ReadFile(b.Path)
	// Require the binary in place
	if err != nil || string(got) != fixture.Message {
		t.Errorf("ensure() = %+v, %v, holding %q, want %q", b, err, got, fixture.Message)
	}
}

// A binary that differs from the pinned checksum is turned away and leaves no binary behind.
func TestEnsureTurnsAwayABinaryThatDiffers(t *testing.T) {
	url := release(t)

	_, err := ensure(t.Context(), url, checksum(fixture.Reply))

	left, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_DATA_HOME"), "o3s", "sops", "*", "*"))
	// Require the checksum's failure and no binary
	if !errors.Is(err, fetch.ErrChecksum) || len(left) != 0 {
		t.Errorf("ensure() = %v, left %v, want ErrChecksum and nothing", err, left)
	}
}
