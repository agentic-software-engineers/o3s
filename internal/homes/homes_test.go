package homes_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// aMachine gives a test a state folder of its own, so its homes stay apart from every other test's.
func aMachine(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
}

// A saved home reads back by its name, from a state folder open to its owner alone.
func TestSaveKeepsTheHomeUnderItsName(t *testing.T) {
	aMachine(t)
	want := homes.Record{Name: fixture.HomeName, Path: fixture.HomeDir}

	err := homes.Save(want)

	got, loadErr := homes.Load(fixture.HomeName)
	// Require the same record back
	if err != nil || loadErr != nil || got != want {
		t.Errorf("Save() = %v, Load() = %+v, %v, want %+v", err, got, loadErr, want)
	}
	info, err := os.Stat(paths.Home(fixture.HomeName))
	// Require the home's state folder for its owner alone
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("%s: %v, want a folder at 0700", paths.Home(fixture.HomeName), err)
	}
}

// A home recorded to start at boot keeps the choice across a save.
func TestSaveKeepsTheStartAtBoot(t *testing.T) {
	aMachine(t)
	want := homes.Record{Name: fixture.HomeName, Path: fixture.HomeDir, Boot: true}

	err := homes.Save(want)

	got, loadErr := homes.Load(fixture.HomeName)
	// Require the choice back
	if err != nil || loadErr != nil || got != want {
		t.Errorf("Save() = %v, Load() = %+v, %v, want %+v", err, got, loadErr, want)
	}
}

// A name this machine lacks is an error that names the home.
func TestLoadNamesAnUnknownHome(t *testing.T) {
	aMachine(t)

	_, err := homes.Load(fixture.HomeName)

	// Require the unknown home named
	if !errors.Is(err, homes.ErrUnknown) {
		t.Errorf("Load(%q) = %v, want ErrUnknown", fixture.HomeName, err)
	}
}

// Every home this machine keeps comes back, sorted by name.
func TestListHandsBackEveryHomeByName(t *testing.T) {
	aMachine(t)
	want := []homes.Record{{Name: fixture.HomeName, Path: fixture.HomeDir}, {Name: homes.Default}}
	// Save every home, the last one first
	for _, r := range slices.Backward(want) {
		// Stop when a home stays unsaved
		if err := homes.Save(r); err != nil {
			t.Fatalf("Setup: Save(%+v) = %v", r, err)
		}
	}

	got := homes.List()

	// Require every home, in name order
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("List() (-want +got):\n%s", diff)
	}
}

// The home whose folder holds a folder is found from that folder and from any folder below it.
func TestHoldingFindsTheHomeAroundAFolder(t *testing.T) {
	aMachine(t)
	dir := t.TempDir()
	// Stop when the home stays unsaved
	if err := homes.Save(homes.Record{Name: fixture.HomeName, Path: dir}); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}

	tests := map[string]bool{dir: true, filepath.Join(dir, ".devcontainer"): true, filepath.Dir(dir): false, dir + "-other": false}
	// Look from every folder
	for folder, want := range tests {
		got, ok := homes.Holding(folder)

		// Report a finding that differs
		if ok != want || (ok && got.Name != fixture.HomeName) {
			t.Errorf("Holding(%s) = %+v, %v, want found %v", folder, got, ok, want)
		}
	}
}

// A home in its VM keeps its files there, so the search for the home around a folder passes over it.
func TestHoldingPassesOverAHomeInItsVM(t *testing.T) {
	aMachine(t)
	// Stop when the home stays unsaved
	if err := homes.Save(homes.Record{Name: homes.Default}); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}

	_, ok := homes.Holding("/")

	// Require the search to come back empty
	if ok {
		t.Error("Holding(/) found a home in its VM, want none")
	}
}

// A removed home takes its state folder with it and reads as unknown.
func TestRemoveForgetsTheHome(t *testing.T) {
	aMachine(t)
	// Stop when the home stays unsaved
	if err := homes.Save(homes.Record{Name: fixture.HomeName}); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}

	err := homes.Remove(fixture.HomeName)

	_, statErr := os.Stat(paths.Home(fixture.HomeName))
	_, loadErr := homes.Load(fixture.HomeName)
	// Require the folder gone and the home unknown
	if err != nil || !errors.Is(statErr, os.ErrNotExist) || !errors.Is(loadErr, homes.ErrUnknown) {
		t.Errorf("Remove() = %v, folder %v, Load() %v, want the home gone", err, statErr, loadErr)
	}
}

// The default home's VM and stack carry the plain name o3s, and every other home's carry o3s followed by its name.
func TestStackNamesTheVMAndTheStack(t *testing.T) {
	tests := map[string]string{homes.Default: "o3s", fixture.HomeName: "o3s-" + fixture.HomeName}
	// Name the VM and the stack of every home
	for name, want := range tests {
		r := homes.Record{Name: name}

		// Report a name that differs
		if r.Stack() != want || r.VM() != want {
			t.Errorf("Record{%q}.Stack() = %q, VM() = %q, want %q", name, r.Stack(), r.VM(), want)
		}
	}
}

// A home's name follows the rules compose takes for a project's name, short enough for the sockets named after it.
func TestAHomesNameFollowsTheComposeRules(t *testing.T) {
	tests := map[string]bool{
		homes.Default: true, "dev-2": true, "a_b": true, "": false, "Dev": false, "-dev": false, "dev.1": false,
		"a23456789012345678901234567890ab": true, "a23456789012345678901234567890abc": false,
	}
	// Check every name
	for name, want := range tests {
		// Report a verdict that differs
		if got := homes.ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v, want %v", name, got, want)
		}
	}
}

// Of two homes whose folders nest, the inner one holds a folder inside it.
func TestHoldingTakesTheInnermostHome(t *testing.T) {
	aMachine(t)
	outer := t.TempDir()
	inner := filepath.Join(outer, fixture.HomeName)
	// Keep the outer home under the default name and the inner one under its own
	for _, r := range []homes.Record{{Name: homes.Default, Path: outer}, {Name: fixture.HomeName, Path: inner}} {
		// Stop when a home stays unsaved
		if err := homes.Save(r); err != nil {
			t.Fatalf("Setup: Save(%+v) = %v", r, err)
		}
	}

	got, ok := homes.Holding(inner)

	// Require the inner home
	if !ok || got.Name != fixture.HomeName {
		t.Errorf("Holding(%s) = %+v, %v, want %s", inner, got, ok, fixture.HomeName)
	}
}

// A home whose VM an engine runs keeps its files in the folder o3s keeps for the home, and reads back with its engine.
func TestVMHomeKeepsItsFilesInItsStateFolder(t *testing.T) {
	aMachine(t)
	want := homes.Record{Name: fixture.HomeName, Engine: homes.CloudHypervisor, Path: paths.HomeFiles(fixture.HomeName)}

	err := homes.Save(homes.VMHome(fixture.HomeName, homes.CloudHypervisor))

	got, loadErr := homes.Load(fixture.HomeName)
	// Require the home with its engine and its files in its state folder
	if err != nil || loadErr != nil || got != want {
		t.Errorf("Save() = %v, Load() = %+v, %v, want %+v", err, got, loadErr, want)
	}
}

// A record tells whether a VM driver runs its stack: a driver for a home whose engine is a VM's, and the home's folder
// alone for one whose record names no VM engine. It tells whether the stack runs in a VM on both sides of the VM.
func TestRecordTellsWhereTheHomeRuns(t *testing.T) {
	tests := []struct {
		name   string
		r      homes.Record
		driven bool
		inVM   bool
	}{
		{"a home in a folder of its own", homes.Record{Name: fixture.HomeName, Path: fixture.HomeDir}, false, false},
		{"a home the browser keeps the files of", homes.VMHome(fixture.HomeName, homes.Browser), true, true},
		{"a home whose stack runs on this machine", homes.Record{Name: fixture.HomeName, Engine: homes.Process, Path: fixture.HomeDir}, false, false},
		{"a home whose VM Cloud Hypervisor runs", homes.VMHome(fixture.HomeName, homes.CloudHypervisor), true, true},
		{"a home whose VM HCS runs", homes.VMHome(fixture.HomeName, homes.HCS), true, true},
		{"a home whose VM Virtualization.framework runs", homes.VMHome(fixture.HomeName, homes.VZ), true, true},
		{"a home its host pushed into this VM", homes.Record{Name: fixture.HomeName, Path: fixture.HomeDir, Guest: true}, false, true},
	}
	// Read every record
	for _, tt := range tests {
		driven, inVM := tt.r.Driven(), tt.r.InVM()

		// Report a reading that differs
		if driven != tt.driven || inVM != tt.inVM {
			t.Errorf("%s: Driven() = %v, InVM() = %v, want %v, %v", tt.name, driven, inVM, tt.driven, tt.inVM)
		}
	}
}

// A home its host pushed into this VM reads back as one whose files the host owns.
func TestSaveKeepsAHomeFromTheHost(t *testing.T) {
	aMachine(t)
	want := homes.Record{Name: fixture.HomeName, Path: fixture.HomeDir, Guest: true}

	err := homes.Save(want)

	got, loadErr := homes.Load(fixture.HomeName)
	// Require the home back as one from its host
	if err != nil || loadErr != nil || got != want {
		t.Errorf("Save() = %v, Load() = %+v, %v, want %+v", err, got, loadErr, want)
	}
}

// A folder's name turns into the name of a home: lowercase, each run of other characters a dash, led by a letter or
// digit, at most 32 characters, and empty where nothing of it is left.
func TestNameFromTurnsAFolderIntoAName(t *testing.T) {
	tests := []struct{ folder, want string }{
		{"my-app", "my-app"},
		{"My App", "my-app"},
		{"web_site.v2", "web_site-v2"},
		{".dotfiles", "dotfiles"},
		{"--draft--", "draft"},
		{"ünïcode", "n-code"},
		{strings.Repeat("a", 40), strings.Repeat("a", 32)},
		{strings.Repeat("a", 31) + " b", strings.Repeat("a", 31)},
		{"...", ""},
		{"", ""},
	}
	// Turn every folder's name
	for _, tt := range tests {
		got := homes.NameFrom(tt.folder)

		// Report a name that differs, or one outside the rules
		if got != tt.want || got != "" && !homes.ValidName(got) {
			t.Errorf("NameFrom(%q) = %q, want %q", tt.folder, got, tt.want)
		}
	}
}

// Each engine that runs a home's stack has a deployment view of its own in the architecture, so the pictures show
// where each engine runs the home.
func TestEachEngineHasItsOwnArchitectureView(t *testing.T) {
	// Each engine reads the view file named after it.
	for _, engine := range []string{homes.CloudHypervisor, homes.HCS, homes.Process, homes.VZ} {
		view, err := os.ReadFile(filepath.Join("..", "..", "docs", "architecture", "views", engine+".yaml"))
		if err != nil {
			t.Fatalf("the architecture draws no view of the engine %s: %v", engine, err)
		}
		// The view shows the engine's own deployment.
		if !slices.Contains(strings.Split(string(view), "\n"), "scope: "+engine) {
			t.Errorf("views/%s.yaml shows no deployment %s", engine, engine)
		}
	}
}
