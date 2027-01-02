package cli_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// onMachine leads the line init prints for a step the home's own machine runs.
const onMachine = "Left to a machine home: "

// filesAlone is a driver that keeps a home's files and leaves every step of its VM to the home's own machine.
type filesAlone struct{}

func (filesAlone) Engine() string                                 { return homes.Browser }
func (filesAlone) Needs() []need.Need                             { return []need.Need{{Name: "engine", Err: vm.ErrOnMachine}} }
func (filesAlone) Create(context.Context, vm.Machine) error       { return vm.ErrOnMachine }
func (filesAlone) Start(context.Context, string) error            { return vm.ErrOnMachine }
func (filesAlone) Stage(context.Context, string) (bool, error)    { return false, vm.ErrOnMachine }
func (filesAlone) NewImage(context.Context, string) (bool, error) { return false, vm.ErrOnMachine }
func (filesAlone) Waiting(context.Context, string) (vm.Waiting, error) {
	return vm.Waiting{}, vm.ErrOnMachine
}
func (filesAlone) Staged(context.Context, string) (time.Time, error) {
	return time.Time{}, vm.ErrOnMachine
}
func (filesAlone) Stop(context.Context, string) error             { return vm.ErrOnMachine }
func (filesAlone) Delete(context.Context, string) error           { return vm.ErrOnMachine }
func (filesAlone) Status(context.Context, string) (string, error) { return vm.StatusAbsent, nil }
func (filesAlone) Vsock(string) relay.VsockHost                   { return relay.VsockHost{} }
func (filesAlone) Exec(context.Context, string, io.Reader, io.Writer, io.Writer, ...string) error {
	return vm.ErrOnMachine
}

// filesAloneFor has a driver that keeps the files alone answer for an engine in the test, the driver that stood for it
// given back once the test ends.
func filesAloneFor(t *testing.T, engine string) {
	t.Helper()
	before, kept := cli.Drivers[engine]
	cli.Drivers[engine] = filesAlone{}
	t.Cleanup(func() {
		delete(cli.Drivers, engine)
		// Give the driver that stood before back its place
		if kept {
			cli.Drivers[engine] = before
		}
	})
}

// A home whose driver leaves its VM to a machine gets its files and no proxy's CA, which that machine's host process
// makes, and init names every step that machine runs.
func TestInitWritesTheFilesOfAHomeWhoseVMRunsOnAMachine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("O3S_SECRETS_DIR", t.TempDir())
	t.Chdir(t.TempDir())
	filesAloneFor(t, homes.Browser)
	r := homes.VMHome(homes.Default, homes.Browser)
	// Stop when the home stays unrecorded
	if err := homes.Save(r); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}
	var out strings.Builder

	_, err := cli.InProcess(t.Context()).Run([]string{"init", "--yes"}, strings.NewReader(""), &out, &out)

	// Stop when init fails
	if err != nil {
		t.Fatalf("init = %v, output:\n%s", err, out.String())
	}
	// Require the home's settings in its folder
	if _, err := os.Stat(filepath.Join(r.Path, config.File)); err != nil {
		t.Errorf("home's settings: %v, output:\n%s", err, out.String())
	}
	// Require no proxy's CA, which the home's machine makes
	if _, err := os.Stat(paths.Proxy()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("proxy's CA folder: %v, want none, output:\n%s", err, out.String())
	}
	// Require a line for every step the home's machine runs
	for _, step := range []string{"make the VM", "start the host process", "ready the stack"} {
		// Name a step left out of the output
		if !strings.Contains(out.String(), onMachine+step) {
			t.Errorf("output lacks %q:\n%s", onMachine+step, out.String())
		}
	}
}

// A release writes the config of a home in its VM with the plain start hook, which the VM's own o3s answers.
func TestInitLeavesTheStartHookOfAVMHomeToTheVM(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("O3S_SECRETS_DIR", t.TempDir())
	t.Chdir(t.TempDir())
	before := release.Version
	release.Version = fixture.Version
	t.Cleanup(func() { release.Version = before })
	filesAloneFor(t, vm.Native{}.Engine())
	var out strings.Builder

	_, err := cli.InProcess(t.Context()).Run([]string{"init", "--yes"}, strings.NewReader(""), &out, &out)

	config, readErr := os.ReadFile(filepath.Join(paths.HomeFiles(homes.Default), ".devcontainer", "devcontainer.json"))
	// Require the plain command as the start hook
	if want := `"initializeCommand": "o3s init"`; err != nil || readErr != nil || !strings.Contains(string(config), want) {
		t.Errorf("init = %v, config lacks %s (%v), output:\n%s", err, want, readErr, out.String())
	}
}

// A home outside its VM turns away where this system's own driver leaves every VM and stack to a machine, naming why,
// and the machine keeps no home.
func TestInitTurnsAwayAHomeOutsideItsVMWhereAMachineRunsTheStack(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	filesAloneFor(t, vm.Native{}.Engine())
	var out strings.Builder

	_, err := cli.InProcess(t.Context()).Run([]string{"init", "--dangerously-skip-vm"}, strings.NewReader(""), &out, &out)

	// Require the usage error that names the machine
	if !errors.Is(err, cli.ErrUsage) || !errors.Is(err, vm.ErrOnMachine) {
		t.Errorf("init --dangerously-skip-vm = %v, want %v naming %v", err, cli.ErrUsage, vm.ErrOnMachine)
	}
	// Require the machine to keep no home
	if all := homes.List(); len(all) != 0 {
		t.Errorf("List() = %+v, want no home", all)
	}
}

// The menu reads a home as one whose VM a machine runs where its driver leaves the VM to one, before the home stands
// by this system's own driver, and after by the driver of the engine its record names.
func TestMenuHomeReadsAHomeWhoseVMRunsOnAMachine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("O3S_SECRETS_DIR", t.TempDir())
	t.Chdir(t.TempDir())
	filesAloneFor(t, vm.Native{}.Engine())
	filesAloneFor(t, homes.Browser)
	before := cli.MenuHome(t.Context())
	// Stop when the home stays unrecorded
	if err := homes.Save(homes.VMHome(homes.Default, homes.Browser)); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}

	after := cli.MenuHome(t.Context())

	// Require both readings to leave the VM to a machine, with no VM state of their own
	if !before.OnMachine || !after.OnMachine || after.VM != "" {
		t.Errorf("MenuHome() = %+v before the home, %+v after, want both on a machine without a VM state", before, after)
	}
}
