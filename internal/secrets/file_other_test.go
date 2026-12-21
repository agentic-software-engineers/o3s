//go:build !js

package secrets_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// Saving writes the file for its owner alone, in a folder for its owner alone, and reads back the same.
func TestSaveKeepsTheFileToItsOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "o3s", secrets.File)
	s := load(t, path)
	// Stop when the value is turned away
	if _, err := s.Set(fixture.Secret, fixture.SecretValue); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := s.Save(path)

	// Stop when the file stays unwritten
	if err != nil {
		t.Fatalf("Save(%q) = %v", path, err)
	}
	file, _ := os.Stat(path)
	dir, _ := os.Stat(filepath.Dir(path))
	// Require the owner alone to read the file and its folder
	if file.Mode().Perm() != 0o600 || dir.Mode().Perm() != 0o700 {
		t.Errorf("Save(%q) modes = file %v, folder %v, want 0600 and 0700", path, file.Mode().Perm(), dir.Mode().Perm())
	}
	got, _ := load(t, path).Value(fixture.Secret)
	// Require the value to read back
	if got != fixture.SecretValue {
		t.Errorf("Value after Save = %q, want %q", got, fixture.SecretValue)
	}
}
