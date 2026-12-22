package secrets_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// Secrets saved in the browser stay in the page's memory, and the files the browser stores hold none of them.
func TestSaveKeepsTheSecretsInMemoryAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "o3s", secrets.File)
	s := load(t, path)
	// Stop when the value is turned away
	if _, err := s.Set(fixture.Secret, fixture.SecretValue); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := s.Save(path)

	// Stop when the secrets stay unkept
	if err != nil {
		t.Fatalf("Save(%q) = %v", path, err)
	}
	_, stored := os.Stat(path)
	// Require the browser's files to lack the secrets file
	if !errors.Is(stored, fs.ErrNotExist) {
		t.Errorf("Stat(%q) = %v, want %v", path, stored, fs.ErrNotExist)
	}
	got, _ := load(t, path).Value(fixture.Secret)
	// Require the value to read back from memory
	if got != fixture.SecretValue {
		t.Errorf("Value after Save = %q, want %q", got, fixture.SecretValue)
	}
}
