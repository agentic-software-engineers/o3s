package agekey_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"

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

// A name outside the names a job's policy takes is turned away.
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

// The names of a home's keys read from their files, in order, and a home without keys names none.
func TestNamesReadsTheKeysInOrder(t *testing.T) {
	dir := t.TempDir()
	_, _ = agekey.Create(dir, fixture.OtherKey)
	_, _ = agekey.Create(dir, fixture.AgeKey)

	got, err := agekey.Names(dir)
	none, noneErr := agekey.Names(filepath.Join(dir, fixture.Repo))

	// Require both names in order, and none for a home without keys
	if want := []string{fixture.OtherKey, fixture.AgeKey}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Names() = %v, %v, want %v", got, err, want)
	}
	// Require no names and no error for a missing folder
	if noneErr != nil || len(none) != 0 {
		t.Errorf("Names() of a missing folder = %v, %v, want none", none, noneErr)
	}
}

// The private half of a key reads as the line of its file that opens what its recipient encrypts.
func TestIdentityReadsThePrivateHalf(t *testing.T) {
	dir := t.TempDir()
	made, err := agekey.Create(dir, fixture.AgeKey)
	// Stop when the key stays unmade
	if err != nil {
		t.Fatalf("Setup: Create() = %v", err)
	}

	got, err := agekey.Identity(dir, fixture.AgeKey)

	id, parseErr := age.ParseHybridIdentity(got)
	// Require the identity of the key's recipient
	if err != nil || parseErr != nil || id.Recipient().String() != made.Recipient {
		t.Errorf("Identity() = %v, %v, want the private half of %.20s…", err, parseErr, made.Recipient)
	}
	// Require a key the folder lacks named as unknown
	if _, err := agekey.Identity(dir, fixture.AbsentName); !errors.Is(err, agekey.ErrUnknown) {
		t.Errorf("Identity(%s) = %v, want ErrUnknown", fixture.AbsentName, err)
	}
}
