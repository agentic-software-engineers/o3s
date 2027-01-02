package cli

import (
	"context"
	"errors"
	"fmt"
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
	execErr  error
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

// Exec runs nothing and ends as the driver holds, so the VM holds no running cage.
func (r restartable) Exec(context.Context, string, io.Reader, io.Writer, io.Writer, ...string) error {
	return r.execErr
}

// aRestart leads a VM the driver runs onto the image it holds staged, with the input given, and hands back the steps
// the driver took, what the command printed and how it ended.
func aRestart(t *testing.T, d restartable, in io.Reader, w vm.Waiting, swap, restart bool) ([]string, string, error) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var steps []string
	d.steps = &steps
	var out strings.Builder
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	cmd.SetIn(in)
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	m := machine{d: d, r: homes.VMHome(homes.Default, homes.Browser), name: fixture.VMName}
	err := leadOnto(cmd, m, w, swap, restart)
	return steps, out.String(), err
}

// urgentImage is a staged image that brings an urgent fix.
var urgentImage = vm.Waiting{Since: fixture.Now, Urgent: fixture.Reason}

// A stopped VM hears that its next start takes the urgent image, and nothing restarts.
func TestAStoppedVMLeavesTheUrgentImageToItsNextStart(t *testing.T) {
	steps, out, err := aRestart(t, restartable{status: string(vmstate.Stopped)}, strings.NewReader(""), urgentImage, false, true)

	// Require no step and the next start named
	if err != nil || len(steps) > 0 || !strings.Contains(out, "next start") {
		t.Errorf("leadOnto() took %v, printed %q, = %v, want no step and the next start named", steps, out, err)
	}
}

// A running VM without a terminal to ask at, and without --restart, keeps running and hears the command that
// restarts it, so --yes alone never stops the cage's work.
func TestARunningVMRestartsOnlyWhenAsked(t *testing.T) {
	steps, out, err := aRestart(t, restartable{status: string(vmstate.Running)}, strings.NewReader(""), urgentImage, false, false)

	// Require no step and the command named
	if err != nil || len(steps) > 0 || !strings.Contains(out, "o3s update image --restart") {
		t.Errorf("leadOnto() took %v, printed %q, = %v, want no step and the command named", steps, out, err)
	}
}

// --restart stops the running VM and starts it onto the new image, and leaves a cage that was stopped as it was.
func TestARestartBootsTheNewImageAndLeavesAStoppedCage(t *testing.T) {
	steps, _, err := aRestart(t, restartable{status: string(vmstate.Running)}, strings.NewReader(""), urgentImage, false, true)

	// Require the stop and the start alone
	if err != nil || strings.Join(steps, " ") != "stop start" {
		t.Errorf("leadOnto() took %v, = %v, want the stop and the start alone", steps, err)
	}
}

// A restart whose new image fails to come up ends as a failure that says the earlier image runs again.
func TestARestartThatRollsBackFails(t *testing.T) {
	_, _, err := aRestart(t, restartable{status: string(vmstate.Running), startErr: vm.ErrRolledBack}, strings.NewReader(""), urgentImage, false, true)

	// Require the rollback as the restart's failure
	if !errors.Is(err, vm.ErrRolledBack) {
		t.Errorf("leadOnto() = %v, want %v", err, vm.ErrRolledBack)
	}
}

// A VM whose cage stays unknown keeps running, so a restart never leaves a running cage down unsaid.
func TestARestartLeavesAVMWhoseCageStaysUnknown(t *testing.T) {
	steps, _, err := aRestart(t, restartable{status: string(vmstate.Running), execErr: vm.ErrAbsent}, strings.NewReader(""), urgentImage, false, true)

	// Require no step and the failure handed back
	if !errors.Is(err, vm.ErrAbsent) || len(steps) > 0 {
		t.Errorf("leadOnto() took %v, = %v, want no step and %v", steps, err, vm.ErrAbsent)
	}
}

// --restart restarts the VM onto any image it holds staged, urgent or not, as the user asked for it.
func TestARestartTakesAnyStagedImage(t *testing.T) {
	steps, _, err := aRestart(t, restartable{status: string(vmstate.Running)}, strings.NewReader(""), vm.Waiting{Since: fixture.Now}, false, true)

	// Require the stop and the start
	if err != nil || strings.Join(steps, " ") != "stop start" {
		t.Errorf("leadOnto() took %v, = %v, want the stop and the start", steps, err)
	}
}

// --restart without a staged image leaves the VM running and says why.
func TestARestartWithoutAStagedImageSaysWhy(t *testing.T) {
	steps, out, err := aRestart(t, restartable{status: string(vmstate.Running)}, strings.NewReader(""), vm.Waiting{}, false, true)

	// Require no step and the reason named
	if err != nil || len(steps) > 0 || !strings.Contains(out, "no new image to restart onto") {
		t.Errorf("leadOnto() took %v, printed %q, = %v, want no step and the reason named", steps, out, err)
	}
}

// An image the update staged without an urgent fix waits for the VM's next start, and nothing restarts.
func TestAStagedImageWithoutAFixWaitsForTheNextStart(t *testing.T) {
	steps, out, err := aRestart(t, restartable{status: string(vmstate.Running)}, strings.NewReader(""), vm.Waiting{Since: fixture.Now}, true, false)

	// Require no step and the next start named
	if err != nil || len(steps) > 0 || !strings.Contains(out, "boots its new image at its next start") {
		t.Errorf("leadOnto() took %v, printed %q, = %v, want no step and the next start named", steps, out, err)
	}
}

// waitsWith is a driver whose VM holds what it gives staged, read with the failure it gives.
type waitsWith struct {
	vm.Driver
	w   vm.Waiting
	err error
}

// CheckUrgent hands back what the VM holds staged, and the failure.
func (d waitsWith) CheckUrgent(context.Context, string) (vm.Waiting, error) { return d.w, d.err }

// An urgent mark that fails to verify counts as none, with a warning, so nobody is asked to stop the cage's work for it.
func TestAMarkThatFailsToVerifyAsksForNoRestart(t *testing.T) {
	var errOut strings.Builder
	d := waitsWith{w: vm.Waiting{Since: fixture.Now}, err: fmt.Errorf("%w: %s", vm.ErrUnattested, fixture.Reason)}
	m := machine{d: d, r: homes.VMHome(homes.Default, "test"), name: fixture.VMName}

	got := waitingImage(t.Context(), &errOut, m, targets{image: true})

	// Require the staged image without a fix, and the warning
	if got != (vm.Waiting{Since: fixture.Now}) || !strings.Contains(errOut.String(), "not urgent") {
		t.Errorf("waitingImage() = %+v, warned %q, want the staged image alone and a warning", got, errOut.String())
	}
}
