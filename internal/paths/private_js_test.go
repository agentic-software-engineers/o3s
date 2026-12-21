package paths_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// A folder in the page's files closes to the page alone, whichever user the page's fs names as its owner.
func TestPrivateMakesAFolderInThePagesFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")

	err := paths.Private(dir)

	info, statErr := os.Stat(dir)
	// Require the folder with mode 0700
	if err != nil || statErr != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Errorf("Private = %v, folder = %v, %v, want a folder with mode 0700", err, info, statErr)
	}
}

// A link in the page's files stays as it is, since the folder it points at lies elsewhere.
func TestPrivateTurnsAwayALinkInThePagesFiles(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	// Stop when the link fails to appear
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("Setup: Symlink = %v", err)
	}

	err := paths.Private(link)

	// Require the link turned away
	if !errors.Is(err, paths.ErrNotPrivate) {
		t.Errorf("Private = %v, want %v", err, paths.ErrNotPrivate)
	}
}
