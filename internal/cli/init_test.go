package cli_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// onMachine leads the line init prints for a step the home's own machine runs.
const onMachine = "Left to a machine home: "

// filesAlone is a driver that keeps a home's files and leaves every step of its VM to the home's own machine.
type filesAlone struct{}

func (filesAlone) Engine() string                                 { return homes.Browser }
func (filesAlone) Check() error                                   { return vm.ErrOnMachine }
func (filesAlone) Create(context.Context, vm.Machine) error       { return vm.ErrOnMachine }
func (filesAlone) Start(context.Context, string) error            { return vm.ErrOnMachine }
func (filesAlone) Stop(context.Context, string) error             { return vm.ErrOnMachine }
func (filesAlone) Delete(context.Context, string) error           { return vm.ErrOnMachine }
func (filesAlone) Status(context.Context, string) (string, error) { return vm.StatusAbsent, nil }
func (filesAlone) Vsock(string) relay.VsockHost                   { return relay.VsockHost{} }
func (filesAlone) Exec(context.Context, string, io.Reader, io.Writer, io.Writer, ...string) error {
	return vm.ErrOnMachine
}

// A home whose driver leaves its VM to a machine gets its files, and init names every step that machine runs.
func TestInitWritesTheFilesOfAHomeWhoseVMRunsOnAMachine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("O3S_SECRETS_DIR", t.TempDir())
	t.Chdir(t.TempDir())
	native, kept := cli.Drivers[homes.Browser]
	cli.Drivers[homes.Browser] = filesAlone{}
	t.Cleanup(func() {
		delete(cli.Drivers, homes.Browser)
		// Give the system's own driver back its place
		if kept {
			cli.Drivers[homes.Browser] = native
		}
	})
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
	// Require the proxy's CA beside the home
	if _, err := os.Stat(filepath.Join(paths.Proxy(), "ca.pem")); err != nil {
		t.Errorf("proxy's CA: %v, output:\n%s", err, out.String())
	}
	// Require a line for every step the home's machine runs
	for _, step := range []string{"make the VM", "start the host process", "ready the stack"} {
		// Name a step left out of the output
		if !strings.Contains(out.String(), onMachine+step) {
			t.Errorf("output lacks %q:\n%s", onMachine+step, out.String())
		}
	}
}
