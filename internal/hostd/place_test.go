package hostd_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// With a runtime folder set, the sockets go into a folder of the home's own inside it, open to its owner alone.
func TestPlacePutsTheSocketsInTheRuntimeFolder(t *testing.T) {
	runtimeDir := sockettest.Dir(t)
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))

	p, err := hostd.PlaceOf(fixture.HomeName, fixture.HomeDir)

	want := filepath.Join(runtimeDir, "o3s", fixture.HomeName)
	// Stop when the place fails to settle
	if err != nil || p.Sockets != want {
		t.Fatalf("PlaceOf sockets = %q, %v, want %q", p.Sockets, err, want)
	}
	info, err := os.Stat(p.Sockets)
	// Require the folder to stand, open to its owner alone where the system knows modes
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Errorf("socket folder = %v, %v, want a folder with mode 0700", info, err)
	}
}

// While the runtime folder is unset, the sockets go into the home's own state folder.
func TestPlacePutsTheSocketsInTheStateFolderOtherwise(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))

	p, err := hostd.PlaceOf(fixture.HomeName, fixture.HomeDir)

	// Require the home's state folder
	if err != nil || p.Sockets != paths.Home(fixture.HomeName) || p.State != paths.Home(fixture.HomeName) {
		t.Errorf("PlaceOf = %+v, %v, want the sockets and the state in %q", p, err, paths.Home(fixture.HomeName))
	}
}

// A folder whose socket paths outgrow the kernel's limit is turned away before anything listens.
func TestPlaceRefusesALongSocketPath(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(sockettest.Dir(t), strings.Repeat("d", 100)))
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))

	_, err := hostd.PlaceOf(fixture.HomeName, fixture.HomeDir)

	// Require the refusal to name the long path
	if !errors.Is(err, hostd.ErrPathTooLong) {
		t.Errorf("PlaceOf with a deep runtime folder = %v, want ErrPathTooLong", err)
	}
}

// The cage's sockets go into a folder of their own inside the sockets folder, apart from the control socket.
func TestPlaceKeepsTheCageSocketsApart(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", sockettest.Dir(t))
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))

	p, err := hostd.PlaceOf(fixture.HomeName, fixture.HomeDir)

	info, statErr := os.Stat(p.Cage)
	// Require the cage's folder inside the sockets folder, standing, with the control socket outside it
	if err != nil || statErr != nil || !info.IsDir() || filepath.Dir(p.Cage) != p.Sockets || filepath.Dir(p.Control()) != p.Sockets {
		t.Errorf("PlaceOf = %+v, %v, cage folder %v, want the cage folder inside %q and the control socket beside it", p, err, statErr, p.Sockets)
	}
}

// The builds' sockets go into a folder of their own inside the sockets folder, apart from the cage's.
func TestPlaceKeepsTheBuildSocketsApart(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", sockettest.Dir(t))
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))

	p, err := hostd.PlaceOf(fixture.HomeName, fixture.HomeDir)

	info, statErr := os.Stat(p.Build)
	// Require the builds' folder inside the sockets folder, standing, apart from the cage's
	if err != nil || statErr != nil || !info.IsDir() || filepath.Dir(p.Build) != p.Sockets || p.Build == p.Cage {
		t.Errorf("PlaceOf = %+v, %v, build folder %v, want a folder of its own inside %q", p, err, statErr, p.Sockets)
	}
}

// A home's grants go into its own state folder on the host, apart from the home's files the cage reads.
func TestPlaceKeepsTheGrantsInTheStateFolder(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))

	p, err := hostd.PlaceOf(fixture.HomeName, fixture.HomeDir)

	want := filepath.Join(paths.Home(fixture.HomeName), grants.File)
	// Require the grants file in the state folder, outside the home's files
	if err != nil || p.Grants() != want || strings.HasPrefix(p.Grants(), p.Home+string(filepath.Separator)) {
		t.Errorf("Grants() = %q, %v, want %q", p.Grants(), err, want)
	}
}

// Working out where a home's host process keeps its files names the same folders as settling its place, and makes none.
func TestLocateMakesNoFolder(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))

	p := hostd.Locate(fixture.HomeName, fixture.HomeDir)

	_, err := os.Stat(p.State)
	// Require the home's folders named and none of them made
	if p.State != paths.Home(fixture.HomeName) || p.Sockets != paths.Sockets(fixture.HomeName) || p.Cage != paths.CageSockets(fixture.HomeName) || p.Build != paths.BuildSockets(fixture.HomeName) || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Locate = %+v, state folder %v, want the home's folders named and none made", p, err)
	}
}
