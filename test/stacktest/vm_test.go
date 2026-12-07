package stacktest

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A home's VM goes away once the test that made it ends, through o3s cage rm --yes in the home's folder.
func TestRemoveVMAtEndRemovesTheVMOnceTheTestEnds(t *testing.T) {
	// Leave the stand-in shell script to the hosts that run one
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for o3s is a shell script")
	}
	bin, dir := t.TempDir(), t.TempDir()
	calls := filepath.Join(bin, "calls")
	script := "#!/bin/sh\necho \"$PWD $*\" >> \"" + calls + "\"\n"
	// Stop when the stand-in for o3s stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "o3s"), []byte(script), 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	t.Run("a test with a home's VM", func(t *testing.T) {
		RemoveVMAtEnd(t, dir)
	})

	got, err := os.ReadFile(calls)
	want := dir + " cage rm --yes"
	// Report a VM that outlives its test
	if err != nil || strings.TrimSpace(string(got)) != want {
		t.Errorf("o3s calls once the test ended = %q, %v, want %q", got, err, want)
	}
}
