//go:build linux || darwin || windows

package cli

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/oom"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// Each system reaches the homes its own engine runs through its native driver, and names an engine it lacks.
func TestDriverOfTakesThisSystemsNativeDriver(t *testing.T) {
	native := vm.Native{}.Engine()

	d, err := driverOf(homes.VMHome(fixture.HomeName, native))

	// Require the native driver for the system's own engine
	if _, ok := d.(vm.Native); err != nil || !ok {
		t.Errorf("driverOf(%s) = %T, %v, want %T", native, d, err, vm.Native{})
	}
	// Name every other engine as one this system lacks
	for _, engine := range []string{homes.CloudHypervisor, homes.HCS, homes.VZ} {
		// Leave out the system's own engine
		if engine == native {
			continue
		}
		_, err := driverOf(homes.VMHome(fixture.HomeName, engine))
		// Report an engine reached without its driver
		if !errors.Is(err, errNoDriver) {
			t.Errorf("driverOf(%s) = %v, want %v", engine, err, errNoDriver)
		}
	}
}

// The host process of a home whose VM a driver runs serves the home's files on this machine over the VM's vsock.
func TestPlaceOfADrivenHomeServesItsFilesOverTheVsock(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))
	t.Setenv("XDG_RUNTIME_DIR", "")
	r := homes.VMHome(fixture.HomeName, vm.Native{}.Engine())

	p, err := placeOf(r)

	// Require the home's files on this machine, reached over the VM's vsock
	if want := (vm.Native{}).Vsock(r.VM()); err != nil || p.Home != paths.HomeFiles(fixture.HomeName) || p.Transport != want {
		t.Errorf("placeOf(%+v) = %+v, %v, want home %s over %+v", r, p, err, paths.HomeFiles(fixture.HomeName), want)
	}
}

// guestShell is a driver whose shell streams the guest's counts at the start and after one kill, then waits until the
// caller stops, and records the command it ran.
type guestShell struct {
	vm.Driver
	ran chan []string
}

// Exec records the command and streams the guest's counts.
func (g guestShell) Exec(ctx context.Context, name string, _ io.Reader, out, _ io.Writer, args ...string) error {
	g.ran <- append([]string{name}, args...)
	_, _ = io.WriteString(out, `{"tops":{"system.slice":{"oom":0,"oom_kill":0}}}`+"\n"+`{"tops":{"system.slice":{"oom":0,"oom_kill":1}}}`+"\n")
	<-ctx.Done()
	return ctx.Err()
}

// The host process of a home whose VM a driver runs learns of the VM's out-of-memory kills through the guest's watch,
// run over the VM's shell.
func TestADrivenHomeFollowsTheGuestsOutOfMemoryKills(t *testing.T) {
	shell := guestShell{ran: make(chan []string, 1)}
	before := drivers[vm.Native{}.Engine()]
	drivers[vm.Native{}.Engine()] = shell
	t.Cleanup(func() { drivers[vm.Native{}.Engine()] = before })
	r := homes.VMHome(fixture.HomeName, vm.Native{}.Engine())
	kills := make(chan oom.Kill, 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() { done <- homeOOM(r)(ctx, func(k oom.Kill) { kills <- k }) }()
	ran := <-shell.ran
	got := <-kills
	cancel()

	want := oom.Kill{Cgroup: "system.slice", Cause: oom.Elsewhere, Count: 1}
	// Require the guest's watch run in the home's VM, and its kill reported
	if diff := cmp.Diff(append([]string{r.VM()}, vm.GuestWatch...), ran); diff != "" || got != want {
		t.Errorf("ran (-want +got):\n%s\nkill %+v, want %+v", diff, got, want)
	}
	// Require a clean end once the caller stops
	if err := <-done; err != nil {
		t.Errorf("the follow = %v, want a clean end", err)
	}
}
