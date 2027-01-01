package cli

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// restartable is a driver whose VM stands as its status says, whose start ends as it holds, and which records the
// steps a restart takes.
type restartable struct {
	vm.Driver
	status   string
	startErr error
	steps    *[]string
}

// Status names where the VM stands.
func (r restartable) Status(context.Context, string) (string, error) { return r.status, nil }

// Stop records the stop.
func (r restartable) Stop(context.Context, string) error {
	*r.steps = append(*r.steps, "stop")
	return nil
}

// Start records the start and ends as the driver holds.
func (r restartable) Start(context.Context, string) error {
	*r.steps = append(*r.steps, "start")
	return r.startErr
}

// Exec runs nothing, so the VM holds no running cage.
func (r restartable) Exec(context.Context, string, io.Reader, io.Writer, io.Writer, ...string) error {
	return nil
}

// aRestart offers a restart onto an urgent image to a VM the driver runs, and hands back the steps the driver took,
// what the offer printed and how it ended.
func aRestart(t *testing.T, d restartable, restart bool) ([]string, string, error) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var steps []string
	d.steps = &steps
	var out strings.Builder
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	m := machine{d: d, r: homes.VMHome(homes.Default, homes.Browser), name: fixture.VMName}
	err := offerRestart(cmd, m, fixture.Reason, restart)
	return steps, out.String(), err
}

// A stopped VM hears that its next start takes the urgent image, and nothing restarts.
func TestAStoppedVMLeavesTheUrgentImageToItsNextStart(t *testing.T) {
	steps, out, err := aRestart(t, restartable{status: string(vmstate.Stopped)}, true)

	// Require no step and the next start named
	if err != nil || len(steps) > 0 || !strings.Contains(out, "next start") {
		t.Errorf("offerRestart() took %v, printed %q, = %v, want no step and the next start named", steps, out, err)
	}
}

// A running VM without a terminal to ask at, and without --restart, keeps running and hears the command that
// restarts it, so --yes alone never stops the cage's work.
func TestARunningVMRestartsOnlyWhenAsked(t *testing.T) {
	steps, out, err := aRestart(t, restartable{status: string(vmstate.Running)}, false)

	// Require no step and the command named
	if err != nil || len(steps) > 0 || !strings.Contains(out, "o3s update image --restart") {
		t.Errorf("offerRestart() took %v, printed %q, = %v, want no step and the command named", steps, out, err)
	}
}

// --restart stops the running VM and starts it onto the new image, and leaves a cage that was stopped as it was.
func TestARestartBootsTheNewImageAndLeavesAStoppedCage(t *testing.T) {
	steps, _, err := aRestart(t, restartable{status: string(vmstate.Running)}, true)

	// Require the stop and the start alone
	if err != nil || strings.Join(steps, " ") != "stop start" {
		t.Errorf("offerRestart() took %v, = %v, want the stop and the start alone", steps, err)
	}
}

// A restart whose new image fails to come up ends as a failure that says the earlier image runs again.
func TestARestartThatRollsBackFails(t *testing.T) {
	_, _, err := aRestart(t, restartable{status: string(vmstate.Running), startErr: vm.ErrRolledBack}, true)

	// Require the rollback as the restart's failure
	if !errors.Is(err, vm.ErrRolledBack) {
		t.Errorf("offerRestart() = %v, want %v", err, vm.ErrRolledBack)
	}
}
