package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/registry/registrytest"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/size"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// The menu names the cage's size by its processors and memory, each part the home leaves out shared with the machine.
func TestMenuNamesTheCagesSize(t *testing.T) {
	memory, err := size.ParseMemory(fixture.VMSetMemory)
	// Stop where the fixture's memory fails to read
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		cpus   int
		memory int64
		want   string
	}{
		{fixture.VMSetCPUs, memory, fmt.Sprintf("%d CPUs · %s", fixture.VMSetCPUs, fixture.VMSetMemory)},
		{1, 0, "1 CPU · shared memory"},
		{0, memory, "shared CPUs · " + fixture.VMSetMemory},
		{0, 0, "shared with this machine"},
	}
	// Name every size
	for _, c := range cases {
		// Report words that differ
		if got := sizeWords(c.cpus, c.memory); got != c.want {
			t.Errorf("sizeWords(%d, %d) = %q, want %q", c.cpus, c.memory, got, c.want)
		}
	}
}

// The menu's check for a newer cli stays out of view until it is in, and runs once for the whole run of the menu.
func TestMenuChecksTheNewerCLIOnce(t *testing.T) {
	release := make(chan struct{})
	checks := 0
	newer := menu.Update{Target: menu.CLI, Name: menu.CLI, Change: fixture.Version + " -> " + fixture.NewerVersion}
	r := newReleases(t.Context(), func(context.Context) menu.Update {
		checks++
		<-release
		return newer
	})
	defer r.end()

	_, early := r.peek()
	close(release)
	r.wait()
	got, late := r.peek()

	// Require nothing before the check is in, the newer cli after it, and a single check
	if early || !late || got != newer || checks != 1 {
		t.Errorf("peek() = %v before and %v, %v after, %d checks, want false, then true with %v, one check", early, late, got, checks, newer)
	}
}

// The menu knows every secret the home names or stores, whether it holds a value, and the home's stores, the clock,
// the stack and the start at boot the machine offers aside, which the engine, the system and the moment decide.
func TestMenuHomeReadsTheHome(t *testing.T) {
	dir := t.TempDir()
	recorded(t, dir)
	t.Chdir(dir)
	secretsDir := t.TempDir()
	t.Setenv("O3S_SECRETS_DIR", secretsDir)
	settings := fmt.Sprintf(`{"$schema": "./.devcontainer/o3s.schema.json", "stores": [{"id": %q}], "hosts": [
  {"name": %q, "ports": [%d], "secrets": [{"name": %q, "inject": ["header"]}], "neededBy": {"run": ["user"]}}
]}`, fixture.Store, fixture.Host, fixture.Port, fixture.Secret)
	// Stop when the settings stay unwritten
	if err := os.WriteFile(filepath.Join(dir, "o3s.json"), []byte(settings), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	var store secrets.Store
	// Stop when the value is turned away
	if _, err := store.Set(fixture.OtherSecret, fixture.SecretValue); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the secrets stay unkept
	if err := store.Save(filepath.Join(secretsDir, secrets.File)); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	got := menuHome(t.Context(), newCatalogs(t.Context()), nil)

	// Require the access unread while no host process answers for the home
	if got.AccessErr == nil {
		t.Error("menuHome() read the access of a home without a host process")
	}
	got.Lookup, got.Now, got.Stack, got.Boots, got.AccessErr = nil, time.Time{}, nil, false, nil
	want := menu.Home{
		Name:    homes.Default,
		Dir:     dir,
		Exists:  true,
		Hosts:   got.Hosts,
		Secrets: []menu.Secret{{Name: fixture.Secret}, {Name: fixture.OtherSecret, Set: true}},
		Stores:  []string{fixture.Store},
		Size:    "shared with this machine",
	}
	// Report a home read otherwise
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("menuHome() (-want +got):\n%s", diff)
	}
	// Require the host the settings name
	if len(got.Hosts) != 1 || got.Hosts[0].Name != fixture.Host {
		t.Errorf("menuHome() hosts = %v, want %s", got.Hosts, fixture.Host)
	}
}

// The menu reads a home recorded for boot as one the machine starts at boot.
func TestMenuHomeReadsTheStartAtBoot(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	// Stop when the home stays unrecorded
	if err := homes.Save(homes.Record{Name: homes.Default, Path: dir, Boot: true}); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}
	t.Chdir(dir)

	got := menuHome(t.Context(), newCatalogs(t.Context()), nil)

	// Require the start at boot
	if !got.AtBoot {
		t.Error("menuHome() AtBoot = false, want true")
	}
}

// A home whose VM a driver runs goes by its name alone, the folder o3s keeps its files in staying out of view.
func TestMenuHomeNamesAVMHomeByItsName(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("O3S_SECRETS_DIR", t.TempDir())
	// Stop when the home stays unrecorded
	if err := homes.Save(homes.VMHome(homes.Default, homes.CloudHypervisor)); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}

	got := menuHome(t.Context(), newCatalogs(t.Context()), nil)

	// Require the home's name and no folder
	if got.Name != homes.Default || got.Dir != "" {
		t.Errorf("menuHome() name, dir = %q, %q, want %q and no folder", got.Name, got.Dir, homes.Default)
	}
}

// On a machine without a home the menu still starts, offering a new home named as the working folder, beside it, with
// what this machine has to run it in its VM and on its own kernel, and a start at boot where the machine offers one.
func TestMenuHomeStartsWithoutAHome(t *testing.T) {
	parent, err := filepath.EvalSymlinks(t.TempDir())
	dir := filepath.Join(parent, fixture.HomeName)
	// Stop where the working folder stays unmade
	if err == nil {
		err = os.Mkdir(dir, 0o700)
	}
	// Stop on a working folder that fails to stand
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Chdir(dir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("O3S_SECRETS_DIR", t.TempDir())
	t.Setenv("PATH", t.TempDir())

	got := menuHome(t.Context(), newCatalogs(t.Context()), nil)

	// Require the needs of both places as this machine has them, each closing with the user's service manager
	if len(got.VMNeeds) < 2 || len(got.ProcessNeeds) != 4 || got.VMNeeds[len(got.VMNeeds)-1].Name != "Service manager" || got.ProcessNeeds[3].Name != "Service manager" {
		t.Errorf("menuHome() needs = %+v and %+v, want the VM's and the stack's, each with the service manager", got.VMNeeds, got.ProcessNeeds)
	}
	got.Lookup, got.Now, got.Stack, got.OnMachine, got.VMNeeds, got.ProcessNeeds = nil, time.Time{}, nil, false, nil, nil
	// Require a new home named as its folder, beside it, offered a start at boot on Linux
	if diff := cmp.Diff(menu.Home{Name: fixture.HomeName, Dir: dir, Boots: runtime.GOOS == "linux"}, got); diff != "" {
		t.Errorf("menuHome() (-want +got):\n%s", diff)
	}
}

// A new home on a machine reached over SSH that names this host offers VS Code for its VM, whose entry o3s prints for
// the machine VS Code runs on, and leaves it out where the host stays unnamed.
func TestMenuHomeOffersVSCodeOverSSH(t *testing.T) {
	tests := []struct {
		name, host string
		want       bool
	}{
		{"a session naming its host", fixture.SSHHost, true},
		{"a session without its host", "", false},
	}
	// Check every session
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			t.Setenv("O3S_SECRETS_DIR", t.TempDir())
			t.Setenv("PATH", t.TempDir())
			t.Setenv("SSH_CONNECTION", fmt.Sprintf("%s %d %s %d", fixture.Address, fixture.Port, fixture.Address, fixture.OtherPort))
			t.Setenv("O3S_SSH_HOST", tt.host)

			got := menuHome(t.Context(), newCatalogs(t.Context()), nil)

			// Report an offer of VS Code that differs
			if got.IDE != tt.want {
				t.Errorf("menuHome() IDE = %v, want %v", got.IDE, tt.want)
			}
		})
	}
}

// aStoreWithTheTool raises a store that offers the tool and an other feature, and hands back the store.
func aStoreWithTheTool(t *testing.T) string {
	t.Helper()
	r, err := registrytest.New()
	// Stop when the registry fails to come up
	if err != nil {
		t.Fatalf("Setup: registrytest.New() = %v", err)
	}
	t.Cleanup(r.Close)
	tool := fmt.Sprintf(`{"id": %q, "version": %q, "customizations": {"o3s": {
  "run": [{"name": %q, "ports": [%d], "secrets": [{"name": %q}]}],
  "env": [{"name": "EXAMPLE_MODE", "value": "strict"}]
}}}`, fixture.Feature, fixture.Version, fixture.Host, fixture.Port, fixture.Secret)
	// Stop when the store fails to publish
	if err := r.PushFeatures("features", tool, fmt.Sprintf(`{"id": %q}`, fixture.OtherFeature)); err != nil {
		t.Fatalf("Setup: PushFeatures() = %v", err)
	}
	return r.Host + "/features"
}

// aHomeIn makes a new home the test works in, with secrets of its own.
func aHomeIn(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	recorded(t, dir)
	t.Chdir(dir)
	t.Setenv("O3S_SECRETS_DIR", t.TempDir())
	// Stop when the home stays unwritten
	if _, err := home.Init(dir, false); err != nil {
		t.Fatalf("Setup: Init() = %v", err)
	}
	return dir
}

// The menu reads a store's features and shows what adding one brings, as feature add prints it.
func TestMenuLookupShowsWhatAFeatureBrings(t *testing.T) {
	store := aStoreWithTheTool(t)
	aHomeIn(t)
	l := menuLookup{ctx: t.Context(), r: &registry.Resolver{}, cats: newCatalogs(t.Context())}

	catalog, err := l.Catalog(store)
	// Stop when the store fails to read
	if err != nil {
		t.Fatalf("Catalog() = %v", err)
	}
	pv, err := l.Add(store + "/" + fixture.Feature)
	// Stop when the preview fails
	if err != nil {
		t.Fatalf("Add() = %v", err)
	}

	// Require the store's features in order
	if diff := cmp.Diff([]menu.Offer{{ID: fixture.OtherFeature}, {ID: fixture.Feature}}, catalog); diff != "" {
		t.Errorf("Catalog() (-want +got):\n%s", diff)
	}
	want := menu.Preview{
		Hosts:   []string{fmt.Sprintf("%s:%d", fixture.Host, fixture.Port)},
		Env:     []string{"EXAMPLE_MODE=strict"},
		Waiting: []string{fixture.Secret},
	}
	// Require the hosts and the env the feature brings, and the secret it waits for
	if diff := cmp.Diff(want, pv); diff != "" {
		t.Errorf("Add() (-want +got):\n%s", diff)
	}
}

// The menu shows what leaves with an installed feature, and lists the features the home installs with their tags.
func TestMenuLookupShowsWhatLeavesWithAFeature(t *testing.T) {
	store := aStoreWithTheTool(t)
	dir := aHomeIn(t)
	pkg := store + "/" + fixture.Feature
	c, err := config.Load(dir)
	// Stop when the settings fail to load
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the tool's host stays out
	if err := c.Need(pkg, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}}); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	dc, err := devcontainer.Load(dir)
	// Stop when the config fails to load
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	dc.SetFeature(pkg, pkg+":"+fixture.Major, nil)
	dc.SetEnv("EXAMPLE_MODE", "strict")
	// Stop when the home fails to save
	if err := saveHome(dir, c, dc); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	l := menuLookup{ctx: t.Context(), r: &registry.Resolver{}, cats: newCatalogs(t.Context())}

	pv, err := l.Remove(pkg)

	// Stop when the preview fails
	if err != nil {
		t.Fatalf("Remove() = %v", err)
	}
	// Require the hosts and the env that leave with the feature
	if diff := cmp.Diff(menu.Preview{Hosts: []string{fmt.Sprintf("%s:%d", fixture.Host, fixture.Port)}, Env: []string{"EXAMPLE_MODE=strict"}}, pv); diff != "" {
		t.Errorf("Remove() (-want +got):\n%s", diff)
	}
	// Require the installed feature with its tag
	if diff := cmp.Diff([]menu.Installed{{Package: pkg, Tag: fixture.Major, Options: map[string]string{}}}, menuHome(t.Context(), newCatalogs(t.Context()), nil).Installed); diff != "" {
		t.Errorf("menuHome().Installed (-want +got):\n%s", diff)
	}
}

// The menu opens at the group an old binary left for it, once, so later menus open as usual.
func TestMenuAtReadsTheGroupOnce(t *testing.T) {
	t.Setenv(menuAtEnv, "update")

	first, second := menuAt(), menuAt()

	// Require the group first and last
	if !cmp.Equal([]string{"update"}, first) || len(second) != 0 {
		t.Errorf("menuAt() = %v then %v, want [update] then nothing", first, second)
	}
}

// recorded keeps a folder as the default home on a machine of the test's own.
func recorded(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	// Stop when the home stays unrecorded
	if err := homes.Save(homes.Record{Name: homes.Default, Path: dir}); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}
}

// The menu inside a home's VM finds the stack its host wrote up to date, the start hook of both sides the same.
func TestMenuFindsTheStackAHostPushedUpToDate(t *testing.T) {
	home.Version, home.Executable = fixture.Version, filepath.Join(fixture.HomeDir, "o3s")
	t.Cleanup(func() { home.Version, home.Executable = "dev", "" })
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	_, initErr := home.Init(dir, homes.VMHome(homes.Default, homes.CloudHypervisor).InVM())
	saveErr := homes.Save(homes.Record{Name: homes.Default, Path: dir, Guest: true})
	// Stop when the pushed home stays unwritten
	if err := errors.Join(initErr, saveErr); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Chdir(dir)

	got, err := MenuHome(t.Context()).Lookup.Updates()

	// Require no update
	if err != nil || len(got) != 0 {
		t.Errorf("Updates() = %+v, %v, want none", got, err)
	}
}

// waitingVM is a driver whose stopped VM takes the image it holds at its next start.
type waitingVM struct {
	vm.Driver
	waits vm.Waiting
}

// Status names the VM as stopped.
func (waitingVM) Status(context.Context, string) (string, error) { return vm.StatusStopped, nil }

// Waiting names the image that waits.
func (w waitingVM) Waiting(context.Context, string) (vm.Waiting, error) { return w.waits, nil }

// A home whose VM has a new image waiting names the day it was staged beside the VM's state, with the urgent fix
// it brings, and one without names the state alone.
func TestMenuHomeNamesTheImageWaitingForTheVM(t *testing.T) {
	at := time.Date(2026, time.December, 31, 12, 0, 0, 0, time.Local)
	for _, c := range []struct {
		name  string
		waits vm.Waiting
		want  []menu.Fact
	}{
		{"waiting", vm.Waiting{Since: at}, []menu.Fact{{Label: "VM", State: status.Unfinished}, {Label: "VM image", Value: "new since 2026-12-31", State: status.Waiting}}},
		{"urgent", vm.Waiting{Since: at, Urgent: fixture.Reason}, []menu.Fact{{Label: "VM", State: status.Unfinished}, {Label: "VM image", Value: "new since 2026-12-31, fixes " + fixture.Reason, State: status.Urgent}}},
		{"current", vm.Waiting{}, []menu.Fact{{Label: "VM", State: status.Unfinished}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			before := Drivers[vm.Native{}.Engine()]
			Drivers[vm.Native{}.Engine()] = waitingVM{waits: c.waits}
			t.Cleanup(func() { Drivers[vm.Native{}.Engine()] = before })

			_, got := vmFacts(t.Context(), homes.VMHome(fixture.HomeName, vm.Native{}.Engine()))

			// Require the VM's fact, and the waiting image's where one waits
			if diff := cmp.Diff(c.want, got); diff != "" {
				t.Errorf("vmFacts() (-want +got):\n%s", diff)
			}
		})
	}
}
