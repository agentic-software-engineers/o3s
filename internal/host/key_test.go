package host

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A home's key is drawn once at its place, and every later read keeps it.
func TestMarkerKeyIsDrawnOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", MarkerKeyFile)
	first, err := MarkerKey(path)

	again, againErr := MarkerKey(path)

	// Require a drawn key, the same on the second read
	if err != nil || againErr != nil || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(first) || again != first {
		t.Errorf("MarkerKey() = %q, %v, then %q, %v, want one drawn key kept", first, err, again, againErr)
	}
}

// A home's key reads back as the one its file holds.
func TestMarkerKeyReadsTheKeyTheFileHolds(t *testing.T) {
	path := filepath.Join(t.TempDir(), MarkerKeyFile)
	// Stop when the key stays unwritten
	if err := os.WriteFile(path, []byte(fixture.MarkerKey+"\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	got, err := MarkerKey(path)

	// Require the key the file holds
	if err != nil || got != fixture.MarkerKey {
		t.Errorf("MarkerKey() = %q, %v, want %q", got, err, fixture.MarkerKey)
	}
}

// A key file that holds no key stops the start, so every secret's marker stays the one the cage holds.
func TestMarkerKeyRefusesAFileThatHoldsNoKey(t *testing.T) {
	tests := map[string]string{
		"an empty file":            "",
		"a file of white space":    " \n\t\n",
		"a file of something else": fixture.SecretValue + "\n",
	}
	// Read each file on its own
	for label, data := range tests {
		t.Run(label, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), MarkerKeyFile)
			// Stop when the file stays unwritten
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatalf("Setup: %v", err)
			}

			got, err := MarkerKey(path)

			after, _ := os.ReadFile(path)
			// Require the file refused and left as it was
			if !errors.Is(err, ErrNoMarkerKey) || got != "" || string(after) != data {
				t.Errorf("MarkerKey() = %q, %v, file %q, want %v and the file kept", got, err, after, ErrNoMarkerKey)
			}
		})
	}
}

// Starts that draw a home's key at once all end with the one key the file keeps.
func TestMarkerKeyHoldsOneKeyForStartsAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", MarkerKeyFile)
	const starts = 32
	keys := make([]string, starts)
	errs := make([]error, starts)
	var wg sync.WaitGroup

	// Draw the key from every start at once
	for i := range starts {
		wg.Go(func() { keys[i], errs[i] = MarkerKey(path) })
	}
	wg.Wait()

	kept, _ := os.ReadFile(path)
	// Require every start to hand back the key the file keeps
	for i := range starts {
		// Report a start that ends with another key
		if errs[i] != nil || keys[i]+"\n" != string(kept) {
			t.Errorf("start %d: MarkerKey() = %q, %v, file holds %q", i, keys[i], errs[i], kept)
		}
	}
}
