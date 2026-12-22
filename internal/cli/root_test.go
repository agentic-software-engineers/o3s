package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
)

// A command works on the home --home names, else the home whose folder holds the working folder, else the only home
// this machine keeps, and names every home where it keeps several.
func TestCurrentHomeFollowsTheFlagThenTheFolderThenTheOnlyHome(t *testing.T) {
	named, elsewhere := t.TempDir(), t.TempDir()
	tests := []struct {
		label, flag, dir string
		kept             []homes.Record
		want             string
	}{
		{"the flag", fixture.HomeName, elsewhere, []homes.Record{{Name: homes.Default}, {Name: fixture.HomeName, Path: named}}, fixture.HomeName},
		{"the folder", "", named, []homes.Record{{Name: homes.Default}, {Name: fixture.HomeName, Path: named}}, fixture.HomeName},
		{"the only home", "", elsewhere, []homes.Record{{Name: fixture.HomeName, Path: named}}, fixture.HomeName},
	}
	// Resolve each case on its own
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			keeping(t, tt.kept)
			homeName = tt.flag
			t.Cleanup(func() { homeName = "" })
			t.Chdir(tt.dir)

			got, err := currentHome()

			// Require the home the case names
			if err != nil || got.Name != tt.want {
				t.Errorf("currentHome() = %+v, %v, want %s", got, err, tt.want)
			}
		})
	}
}

// Where the machine keeps several homes and neither the flag nor the folder names one, every home is named.
func TestCurrentHomeNamesSeveralHomes(t *testing.T) {
	keeping(t, []homes.Record{{Name: homes.Default}, {Name: fixture.HomeName, Path: t.TempDir()}})
	t.Chdir(t.TempDir())

	_, err := currentHome()

	// Require both homes named, with the flag that picks one
	if !errors.Is(err, errSeveralHomes) || !strings.Contains(err.Error(), fixture.HomeName+", "+homes.Default) || !strings.Contains(err.Error(), "--home") {
		t.Errorf("currentHome() = %v, want errSeveralHomes naming both homes and --home", err)
	}
}

// keeping records the homes on a machine of the test's own.
func keeping(t *testing.T, kept []homes.Record) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	// Record every home
	for _, r := range kept {
		// Stop when a home stays unrecorded
		if err := homes.Save(r); err != nil {
			t.Fatalf("Setup: Save(%+v) = %v", r, err)
		}
	}
}

// A name this machine lacks is an error that names it, and a machine without a home points at init.
func TestCurrentHomeNamesWhatIsMissing(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	_, unknown := func() (homes.Record, error) {
		homeName = fixture.HomeName
		defer func() { homeName = "" }()
		return currentHome()
	}()
	_, none := currentHome()

	// Require the unknown name and the missing home told apart
	if !errors.Is(unknown, homes.ErrUnknown) || !errors.Is(none, errNoHomeYet) {
		t.Errorf("currentHome() = %v and %v, want ErrUnknown and errNoHomeYet", unknown, none)
	}
}
