package usagetest

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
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

// steps are the steps of a path two answers long, as the walk names them.
func steps() []Step {
	return []Step{{Question: "first", Answer: "second"}, {Question: "second", Answer: "third"}}
}

// saved reads the record a walk saved for a setup.
func saved(t *testing.T, root string, s Setup) Record {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, s.Name(), "walk.json"))
	// Stop where the record is missing
	if err != nil {
		t.Fatalf("ReadFile() = %v", err)
	}
	var got Record
	// Stop where the record reads as something else than JSON
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal() = %v", err)
	}
	return got
}

// Keep writes a screen into the folder of its setup and path, named by its step.
func TestKeepWritesEachScreenUnderItsPathAndStep(t *testing.T) {
	root, s := t.TempDir(), first(t)
	w := NewWalk(root, s)
	path := w.Path(steps(), "ends")

	err := w.Keep(path, 1, screen)

	// Stop where the screen stays unwritten
	if err != nil {
		t.Fatalf("Keep() = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, s.Name(), "0000", "01.ansi"))
	// Stop where the screen is missing from its place
	if err != nil {
		t.Fatalf("ReadFile() = %v", err)
	}
	// Report a screen that differs from the one kept
	if string(got) != screen {
		t.Errorf("kept %q, want %q", got, screen)
	}
}

// Save records every path with its steps, the screen each step kept, and how the path ends.
func TestSaveRecordsEveryPathWithItsScreens(t *testing.T) {
	root, s := t.TempDir(), first(t)
	w := NewWalk(root, s)
	one := w.Path(steps(), "ends")
	two := w.Path(steps()[:1], "asks")
	// Keep the screen of every step
	for _, keep := range []struct{ path, step int }{{one, 0}, {one, 1}, {two, 0}} {
		// Stop where a screen stays unkept
		if err := w.Keep(keep.path, keep.step, screen); err != nil {
			t.Fatalf("Setup: Keep() = %v", err)
		}
	}

	err := w.Save()

	// Stop where the record stays unwritten
	if err != nil {
		t.Fatalf("Save() = %v", err)
	}
	want := Record{Paths: []RecordedPath{
		{Steps: []Step{{Question: "first", Answer: "second", Screen: "0000/00.ansi"}, {Question: "second", Answer: "third", Screen: "0000/01.ansi"}}, End: "ends"},
		{Steps: []Step{{Question: "first", Answer: "second", Screen: "0001/00.ansi"}}, End: "asks"},
	}}
	// Report a record that differs
	if diff := cmp.Diff(want, saved(t, root, s)); diff != "" {
		t.Errorf("walk.json differs (-want +got):\n%s", diff)
	}
}

// A step the walk leaves unreached keeps its answer and names no screen.
func TestSaveLeavesOutTheScreenOfAStepNeverReached(t *testing.T) {
	root, s := t.TempDir(), first(t)
	w := NewWalk(root, s)
	path := w.Path(steps(), "ends")
	// Stop where the first screen stays unkept
	if err := w.Keep(path, 0, screen); err != nil {
		t.Fatalf("Setup: Keep() = %v", err)
	}

	err := w.Save()

	// Stop where the record stays unwritten
	if err != nil {
		t.Fatalf("Save() = %v", err)
	}
	want := []Step{{Question: "first", Answer: "second", Screen: "0000/00.ansi"}, {Question: "second", Answer: "third"}}
	// Report steps that differ
	if diff := cmp.Diff(want, saved(t, root, s).Paths[0].Steps); diff != "" {
		t.Errorf("steps differ (-want +got):\n%s", diff)
	}
}

// Keep turns away a step beyond the path's answers, which has no place in the record.
func TestKeepTurnsAwayAStepBeyondThePath(t *testing.T) {
	w := NewWalk(t.TempDir(), first(t))
	path := w.Path(steps(), "ends")

	err := w.Keep(path, 2, screen)

	// Report a step taken in
	if err == nil {
		t.Errorf("Keep() = nil, want an error")
	}
}

// A walk without a folder writes nothing, so a run outside CI stays as it is.
func TestWalkWritesNothingWithoutAFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	w := NewWalk("", first(t))
	path := w.Path(steps(), "ends")

	err := errors.Join(w.Keep(path, 0, screen), w.Save())

	// Report a write that failed
	if err != nil {
		t.Errorf("Keep() and Save() = %v, want nil", err)
	}
	entries, err := os.ReadDir(".")
	// Stop where the folder stays unread
	if err != nil {
		t.Fatalf("ReadDir() = %v", err)
	}
	// Report anything written
	if len(entries) != 0 {
		t.Errorf("the walk wrote %d entries, want none", len(entries))
	}
}
