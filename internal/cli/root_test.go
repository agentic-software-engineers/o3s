package cli

import (
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
)

// A command works on the home --home names, else the home whose folder holds the working folder, else the default home.
func TestCurrentHomeFollowsTheFlagThenTheFolderThenTheDefault(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	named, elsewhere := t.TempDir(), t.TempDir()
	// Keep a default home in its VM and a named one on this machine
	for _, r := range []homes.Record{{Name: homes.Default}, {Name: fixture.HomeName, Path: named}} {
		// Stop when a home stays unrecorded
		if err := homes.Save(r); err != nil {
			t.Fatalf("Setup: Save(%+v) = %v", r, err)
		}
	}
	tests := []struct {
		label, flag, dir, want string
	}{
		{"the flag", fixture.HomeName, elsewhere, fixture.HomeName},
		{"the folder", "", named, fixture.HomeName},
		{"the default", "", elsewhere, homes.Default},
	}
	// Resolve each case on its own
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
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
