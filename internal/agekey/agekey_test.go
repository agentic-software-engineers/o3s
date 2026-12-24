package agekey_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A new key reads back with the recipient it was made with, a post-quantum age recipient.
func TestCreateMakesAKeyThatLoadsBack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keys")

	made, err := agekey.Create(dir, fixture.AgeKey)

	// Stop when the key stays unmade
	if err != nil {
		t.Fatalf("Create() = %v", err)
	}
	got, err := agekey.Load(dir, fixture.AgeKey)
	// Require the same recipient on load
	if err != nil || got != made {
		t.Errorf("Load() = %+v, %v, want %+v", got, err, made)
	}
	// Require an age recipient
	if !strings.HasPrefix(made.Recipient, "age1pq1") {
		t.Errorf("Recipient = %.20s…, want age1pq1…", made.Recipient)
	}
}

// A key file and its folder are open to their owner alone.
func TestCreateKeepsTheKeyToItsOwner(t *testing.T) {
	// Skip a system whose files carry no Unix modes
	if runtime.GOOS == "windows" {
		t.Skip("modes are Unix's")
	}
	dir := filepath.Join(t.TempDir(), "keys")

	_, err := agekey.Create(dir, fixture.AgeKey)

	file, _ := os.Stat(agekey.Path(dir, fixture.AgeKey))
	folder, _ := os.Stat(dir)
	// Require the owner's modes
	if err != nil || file.Mode().Perm() != 0o600 || folder.Mode().Perm() != 0o700 {
		t.Errorf("Create() = %v, modes %v and %v, want 0600 and 0700", err, file.Mode(), folder.Mode())
	}
}

// A name the folder holds already is turned away, and the key it names stays as it was.
func TestCreateKeepsAKeyOfTheSameName(t *testing.T) {
	dir := t.TempDir()
	first, _ := agekey.Create(dir, fixture.AgeKey)

	_, err := agekey.Create(dir, fixture.AgeKey)

	got, _ := agekey.Load(dir, fixture.AgeKey)
	// Require the name turned away and the first key kept
	if !errors.Is(err, agekey.ErrExists) || got != first {
		t.Errorf("Create() = %v, kept %v, want ErrExists and the first key", err, got == first)
	}
}

// A name a job's policy could never name is turned away.
func TestCreateTurnsAwayAnUppercaseName(t *testing.T) {
	_, err := agekey.Create(t.TempDir(), fixture.Secret)

	// Require the name turned away
	if !errors.Is(err, agekey.ErrInvalid) {
		t.Errorf("Create(%q) = %v, want ErrInvalid", fixture.Secret, err)
	}
}

// A name the folder lacks reads as unknown.
func TestLoadNamesAMissingKeyUnknown(t *testing.T) {
	_, err := agekey.Load(t.TempDir(), fixture.AgeKey)

	// Require the unknown key
	if !errors.Is(err, agekey.ErrUnknown) {
		t.Errorf("Load() = %v, want ErrUnknown", err)
	}
}

// Listing reads every key by its name in order, and a folder yet to exist as none.
func TestListReadsEveryKeyInOrder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keys")
	empty, err := agekey.List(dir)
	// Stop when the missing folder fails to read as empty
	if err != nil || len(empty) != 0 {
		t.Fatalf("List() of a missing folder = %v, %v, want none", empty, err)
	}
	other, _ := agekey.Create(dir, "z-"+fixture.AgeKey)
	first, _ := agekey.Create(dir, fixture.AgeKey)

	got, err := agekey.List(dir)

	// Require both keys by name
	if err != nil || len(got) != 2 || got[0] != first || got[1] != other {
		t.Errorf("List() = %v, %v, want %s then %s", got, err, first.Name, other.Name)
	}
}
