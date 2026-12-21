package cli_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// init on a new home in the browser writes the home's files and leaves the proxy's CA, its VM, its host process and its
// stack to a machine, as the menu's init runs it.
func TestInitMakesABrowserHome(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("O3S_SECRETS_DIR", t.TempDir())
	t.Chdir(t.TempDir())
	var out strings.Builder

	_, err := cli.InProcess(t.Context()).Run([]string{"init", "--yes"}, strings.NewReader(""), &out, &out)

	// Stop when init fails
	if err != nil {
		t.Fatalf("init = %v, output:\n%s", err, out.String())
	}
	r, err := homes.Load(homes.Default)
	// Require the home recorded as one the browser keeps
	if err != nil || r.Engine != homes.Browser {
		t.Fatalf("Load() = %+v, %v, want engine %s", r, err, homes.Browser)
	}
	// Require the home's settings in its folder
	if _, err := os.Stat(filepath.Join(r.Path, config.File)); err != nil {
		t.Errorf("home's settings: %v, output:\n%s", err, out.String())
	}
	// Require a line for the proxy's CA and the VM the home's machine makes
	for _, step := range []string{"make the proxy's CA", "make the VM"} {
		// Name a step left out of the output
		if !strings.Contains(out.String(), onMachine+step) {
			t.Errorf("output lacks %q:\n%s", onMachine+step, out.String())
		}
	}
	// Require the page's files to hold no proxy's CA
	if _, err := os.Stat(paths.Proxy()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("proxy's CA folder: %v, want none", err)
	}
}

// init in the browser turns away a home outside its VM, which runs on a machine's own kernel, and names the machine.
func TestInitTurnsAwayABrowserHomeOutsideItsVM(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", "")
	t.Chdir(t.TempDir())
	var out strings.Builder

	_, err := cli.InProcess(t.Context()).Run([]string{"init", "--dangerously-skip-vm"}, strings.NewReader(""), &out, &out)

	// Require the usage error that names the machine
	if !errors.Is(err, cli.ErrUsage) || !errors.Is(err, vm.ErrOnMachine) {
		t.Errorf("init --dangerously-skip-vm = %v, want %v naming %v", err, cli.ErrUsage, vm.ErrOnMachine)
	}
}
