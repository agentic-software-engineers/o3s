package stacktest

import (
	"os"
	"path/filepath"
	"testing"
)

// A build leaves the home folder a test points at untouched, so the folder removes cleanly once the test ends.
func TestGoBuildLeavesTheTestsHomeUntouched(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	out, err := goBuild(t, []string{"CGO_ENABLED=0", "GOOS=linux"}, "-o", filepath.Join(t.TempDir(), "probe"), "./test/stacktest/probe")

	// Require the build to succeed
	if err != nil {
		t.Fatalf("goBuild = %v\n%s", err, out)
	}
	entries, err := os.ReadDir(home)
	// Require the test's home as empty as the test made it
	if err != nil || len(entries) != 0 {
		t.Errorf("the test's home holds %d entries, %v, want none", len(entries), err)
	}
}
