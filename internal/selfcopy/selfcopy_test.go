package selfcopy_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/selfcopy"
)

// running reads the program the test runs as, the one a copy carries.
func running(t *testing.T) (string, []byte) {
	t.Helper()
	exe, err := os.Executable()
	// Stop when the program stays unknown
	if err != nil {
		t.Fatalf("Setup: os.Executable = %v", err)
	}
	data, err := os.ReadFile(exe)
	// Stop when the program stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", exe, err)
	}
	return filepath.Base(exe), data
}

// A program copies itself into the folder under its own name, whole, and open to run and read for every user.
func TestAProgramCopiesItselfIntoTheFolder(t *testing.T) {
	dir := t.TempDir()
	name, want := running(t)

	err := selfcopy.Into(dir)

	got, readErr := os.ReadFile(filepath.Join(dir, name))
	// Require the whole program under its name
	if err != nil || readErr != nil || !bytes.Equal(got, want) {
		t.Fatalf("Into = %v, read = %v, copy matches = %v, want the whole program", err, readErr, bytes.Equal(got, want))
	}
	info, _ := os.Stat(filepath.Join(dir, name))
	// Require the copy open to run and read for every user, where the system keeps such modes
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o555 {
		t.Errorf("mode = %v, want r-xr-xr-x", info.Mode().Perm())
	}
}

// A program copies itself again over the copy an earlier run left, as a stack's every start runs the copy.
func TestAProgramCopiesItselfOverAnEarlierCopy(t *testing.T) {
	dir := t.TempDir()
	name, want := running(t)
	// Leave an earlier, read-only copy in place
	if err := os.WriteFile(filepath.Join(dir, name), []byte("earlier"), 0o555); err != nil { //nolint:gosec // an earlier copy is read-only for every user, as the copy leaves it
		t.Fatalf("Setup: write the earlier copy = %v", err)
	}

	err := selfcopy.Into(dir)

	got, readErr := os.ReadFile(filepath.Join(dir, name))
	// Require the program in place of the earlier copy
	if err != nil || readErr != nil || !bytes.Equal(got, want) {
		t.Errorf("Into over an earlier copy = %v, read = %v, copy matches = %v, want the whole program", err, readErr, bytes.Equal(got, want))
	}
}

// A program copies itself and leaves every other entry of the folder as it is.
func TestAProgramLeavesTheFoldersOtherEntriesAsTheyAre(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "other")
	// Hold another entry in the folder
	if err := os.WriteFile(other, []byte("other"), 0o600); err != nil {
		t.Fatalf("Setup: write the other entry = %v", err)
	}

	err := selfcopy.Into(dir)

	got, readErr := os.ReadFile(other)
	// Require the other entry untouched
	if err != nil || readErr != nil || string(got) != "other" {
		t.Errorf("Into = %v, other entry = %q, %v, want it untouched", err, got, readErr)
	}
}

// A program links each further name to its copy, so it runs under each of them, over a link an earlier run left.
func TestAProgramLinksEachFurtherNameToItsCopy(t *testing.T) {
	dir := t.TempDir()
	name, _ := running(t)
	// Leave an earlier link in place of one name
	if err := os.Symlink("earlier", filepath.Join(dir, "second")); err != nil {
		t.Fatalf("Setup: link the earlier name = %v", err)
	}

	err := selfcopy.Into(dir, "first", "second")

	// Require each name to lead to the copy beside it
	for _, alias := range []string{"first", "second"} {
		target, readErr := os.Readlink(filepath.Join(dir, alias))
		// Report a name that leads elsewhere
		if err != nil || readErr != nil || target != name {
			t.Errorf("Into = %v, %s leads to %q, %v, want %s", err, alias, target, readErr, name)
		}
	}
}
