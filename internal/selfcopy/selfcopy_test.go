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

// The folder holds the program alone once it copies itself, so a tool an earlier image named otherwise stays out of the
// container that mounts the folder.
func TestAProgramLeavesTheFolderToItselfAlone(t *testing.T) {
	dir := t.TempDir()
	name, _ := running(t)
	// Leave a tool of an earlier image in place
	if err := os.WriteFile(filepath.Join(dir, "earlier-tool"), []byte("earlier"), 0o600); err != nil {
		t.Fatalf("Setup: write the earlier tool = %v", err)
	}

	err := selfcopy.Into(dir)

	entries, readErr := os.ReadDir(dir)
	// Require the program alone in the folder
	if err != nil || readErr != nil || len(entries) != 1 || entries[0].Name() != name {
		t.Errorf("Into = %v, folder = %v, %v, want %s alone", err, entries, readErr, name)
	}
}
