package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// The cage's login key is made once, readable by its owner alone, and a later call hands back the same public half.
func TestLoginKeyIsMadeOnceAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cage-ssh", cageKeyFile)

	first, err := loginKey(path)
	// Stop when the key fails to appear
	if err != nil {
		t.Fatalf("loginKey() = %v", err)
	}
	again, err := loginKey(path)

	// Require the same public half from the kept key
	if err != nil || again != first {
		t.Errorf("loginKey() again = %q, %v, want %q", again, err, first)
	}
	info, err := os.Stat(path)
	// Require the key readable by its owner alone
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the key's mode = %v, %v, want 0600", info, err)
	}
}
