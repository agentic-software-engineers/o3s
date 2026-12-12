package usagetest

import (
	"os"
	"path/filepath"
	"testing"
)

// screen is a screen as the terminal shows it, one word in the accent's color.
const screen = "\x1b[36mword\x1b[m    \n        "

// first is the table's first setup.
func first(t *testing.T) Setup {
	t.Helper()
	setups, err := Setups()
	// Stop where the table stays unread
	if err != nil {
		t.Fatalf("Setup: Setups() = %v", err)
	}
	return setups[0]
}

// Keep writes a screen into the folder of its setup and path, named by its step.
func TestKeepWritesEachScreenUnderItsPathAndStep(t *testing.T) {
	root, s := t.TempDir(), first(t)

	err := Keep(root, s, 7, 2, screen)

	// Stop where the screen stays unwritten
	if err != nil {
		t.Fatalf("Keep() = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, s.Name(), "0007", "02.ansi"))
	// Stop where the screen is missing from its place
	if err != nil {
		t.Fatalf("ReadFile() = %v", err)
	}
	// Report a screen that differs from the one kept
	if string(got) != screen {
		t.Errorf("kept %q, want %q", got, screen)
	}
}

// Keep writes nothing where no folder is named, so a run outside CI stays as it is.
func TestKeepWritesNothingWithoutAFolder(t *testing.T) {
	t.Chdir(t.TempDir())

	err := Keep("", first(t), 7, 2, screen)

	// Report a write that failed
	if err != nil {
		t.Errorf("Keep() = %v, want nil", err)
	}
	entries, err := os.ReadDir(".")
	// Stop where the folder stays unread
	if err != nil {
		t.Fatalf("ReadDir() = %v", err)
	}
	// Report anything written
	if len(entries) != 0 {
		t.Errorf("Keep() wrote %d entries, want none", len(entries))
	}
}

// NamePaths lists every path of the walk by its index, as the folders of its screens name it.
func TestNamePathsListsEveryPathByIndex(t *testing.T) {
	root, s := t.TempDir(), first(t)

	err := NamePaths(root, s, []string{"first / second → ends", "first / third → asks"})

	// Stop where the list stays unwritten
	if err != nil {
		t.Fatalf("NamePaths() = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, s.Name(), "paths.txt"))
	// Stop where the list is missing
	if err != nil {
		t.Fatalf("ReadFile() = %v", err)
	}
	want := "0000\tfirst / second → ends\n0001\tfirst / third → asks\n"
	// Report a list that differs
	if string(got) != want {
		t.Errorf("paths.txt = %q, want %q", got, want)
	}
}
