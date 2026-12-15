//go:build unix

package paths_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// A folder that is missing appears open to its owner alone.
func TestPrivateMakesAMissingFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")

	err := paths.Private(dir)

	info, statErr := os.Stat(dir)
	// Require the folder with mode 0700
	if err != nil || statErr != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Errorf("Private = %v, folder = %v, %v, want a folder with mode 0700", err, info, statErr)
	}
}

// A folder an earlier run left open to others closes to its owner alone.
func TestPrivateTightensAWiderFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "open")
	// Stop when the open folder fails to appear
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatalf("Setup: Mkdir = %v", err)
	}

	err := paths.Private(dir)

	info, statErr := os.Stat(dir)
	// Require mode 0700
	if err != nil || statErr != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("Private = %v, mode = %v, %v, want 0700", err, info.Mode().Perm(), statErr)
	}
}

// A link in the folder's place is turned away, so the folder it points to keeps its mode.
func TestPrivateTurnsAwayALink(t *testing.T) {
	root := t.TempDir()
	target, link := filepath.Join(root, "target"), filepath.Join(root, "link")
	// Stop when the target or the link fails to appear
	if err := errors.Join(os.Mkdir(target, 0o750), os.Symlink(target, link)); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := paths.Private(link)

	info, statErr := os.Stat(target)
	// Require the link turned away and the target as it was
	if !errors.Is(err, paths.ErrNotPrivate) || statErr != nil || info.Mode().Perm() != 0o750 {
		t.Errorf("Private = %v, target mode = %v, %v, want ErrNotPrivate and 0750", err, info.Mode().Perm(), statErr)
	}
}
