package paths_test

import (
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// Each base folder follows its XDG variable when absolute, and the spec's default otherwise.
func TestBaseFoldersFollowXDG(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	tests := []struct {
		name, value string
		want        []string
	}{
		{"defaults", "", []string{home + "/.config/o3s", home + "/.local/state/o3s", home + "/.local/share/o3s"}},
		{"absolute variables", "/xdg", []string{"/xdg/config/o3s", "/xdg/state/o3s", "/xdg/data/o3s"}},
		{"relative variables, which the spec says to pass over", "xdg", []string{home + "/.config/o3s", home + "/.local/state/o3s", home + "/.local/share/o3s"}},
	}
	// Check every setting of the variables
	for _, tt := range tests {
		// Set each variable where the case names one
		for _, kind := range []string{"CONFIG", "STATE", "DATA"} {
			value := ""
			// Point the variable below the case's base
			if tt.value != "" {
				value = filepath.Join(tt.value, map[string]string{"CONFIG": "config", "STATE": "state", "DATA": "data"}[kind])
			}
			t.Setenv("XDG_"+kind+"_HOME", value)
		}

		got := []string{paths.Config(), paths.State(), paths.Data()}

		// Report folders that differ
		if diff := cmp.Diff(tt.want, got); diff != "" {
			t.Errorf("%s (-want +got):\n%s", tt.name, diff)
		}
	}
}

// The folders o3s keeps per purpose sit below the base folders they belong to.
func TestPurposeFoldersSitBelowTheirBase(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/state")
	t.Setenv("XDG_DATA_HOME", "/data")

	got := []string{paths.Proxy(), paths.Devcontainers(), paths.SSH()}

	// Report folders that differ
	if diff := cmp.Diff([]string{"/state/o3s/proxy", "/data/o3s/devcontainers", "/state/o3s/ssh"}, got); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

// Each home gets a folder of its own below the homes folder, named after the home.
func TestHomeNamesAFolderPerHome(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/state")

	got := paths.Home(fixture.HomeName)

	// Require the home's folder below the homes folder, under its name
	if want := filepath.Join("/state", "o3s", "homes", fixture.HomeName); got != want {
		t.Errorf("Home(%q) = %q, want %q", fixture.HomeName, got, want)
	}
}

// A home in its VM keeps the files the host serves it from in a folder inside the home's own folder, named as the
// folder its VM holds them in.
func TestHomeFilesSitInTheHomesFolder(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/state")

	got := paths.HomeFiles(fixture.HomeName)

	// Require a folder inside the home's own folder, named as the VM's
	if want := filepath.Join(paths.Home(fixture.HomeName), "o3s"); got != want {
		t.Errorf("HomeFiles(%q) = %q, want %q", fixture.HomeName, got, want)
	}
}

// A home's sockets live in a folder of its own in the runtime folder where the system names one, and in the home's state
// folder otherwise, with the cage's sockets in a subfolder of their own.
func TestSocketsFollowTheRuntimeFolder(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/state")
	home := fixture.HomeName
	tests := map[string]struct {
		runtime string
		want    string
	}{
		"runtime folder":    {"/run/user/1000", filepath.Join("/run/user/1000", "o3s", home)},
		"no runtime folder": {"", paths.Home(home)},
		"relative runtime":  {"run", paths.Home(home)},
	}
	// Check each runtime setting on its own
	for label, tt := range tests {
		t.Run(label, func(t *testing.T) {
			t.Setenv("XDG_RUNTIME_DIR", tt.runtime)

			got := []string{paths.Sockets(home), paths.BuildSockets(home), paths.CageSockets(home)}

			// Require the folder with the builds' and the cage's subfolders in it
			if diff := cmp.Diff([]string{tt.want, filepath.Join(tt.want, "build"), filepath.Join(tt.want, "cage")}, got); diff != "" {
				t.Errorf("sockets (-want +got):\n%s", diff)
			}
		})
	}
}

// A folder below the user's home folder reads from ~, as a shell writes it, and any other folder stays whole.
func TestShortWritesTheHomeFolderAsTilde(t *testing.T) {
	t.Setenv("HOME", fixture.UserHome)
	tests := map[string]string{
		fixture.HomeDir:            "~/o3s",
		fixture.UserHome:           "~",
		fixture.UserHome + "2/o3s": fixture.UserHome + "2/o3s",
		"/srv/o3s":                 "/srv/o3s",
		"":                         "",
	}
	// Check every folder
	for dir, want := range tests {
		got := paths.Short(dir)

		// Report a folder written another way
		if got != want {
			t.Errorf("Short(%q) = %q, want %q", dir, got, want)
		}
	}
}
