package vm_test

import (
	"context"
	"io"
	"slices"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/oom"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// shell is a fake VM shell whose first run streams the counts it starts from and one kill and ends, as a connection that drops, and whose later runs
// wait until the caller stops.
type shell struct {
	mu    sync.Mutex
	calls [][]string
	// again closes once the second run starts.
	again chan struct{}
}

// Exec records the command and streams the fake watch.
func (s *shell) Exec(ctx context.Context, name string, _ io.Reader, out, _ io.Writer, args ...string) error {
	s.mu.Lock()
	s.calls = append(s.calls, append([]string{name}, args...))
	first := len(s.calls) == 1
	// Tell the test the watch runs again
	if len(s.calls) == 2 {
		close(s.again)
	}
	s.mu.Unlock()
	// Stream one kill and drop the connection on the first run
	if first {
		_, err := io.WriteString(out, `{"tops":{"system.slice":{"oom":0,"oom_kill":0}}}`+"\n\n"+`{"tops":{"system.slice":{"oom":0,"oom_kill":1}}}`+"\n")
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

// runs hands back the commands the shell ran so far.
func (s *shell) runs() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

// The host follows the VM's out-of-memory kills by running the guest's watch through the VM's shell, again once its
// connection ends.
func TestFollowOOMRunsTheGuestsWatchThroughTheShell(t *testing.T) {
	s := &shell{again: make(chan struct{})}
	kills := make(chan oom.Kill, 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)
		vm.FollowOOM(ctx, s, fixture.VMName, func(k oom.Kill) { kills <- k })
	}()
	got := <-kills
	<-s.again
	cancel()
	<-done

	command := append([]string{fixture.VMName}, vm.GuestWatch...)
	want := [][]string{command, command}
	// Require the kill and the watch run again after its connection ended
	if diff := cmp.Diff(want, s.runs()); diff != "" || got != (oom.Kill{Cgroup: "system.slice", Cause: oom.Elsewhere, Count: 1}) {
		t.Errorf("kill %+v, runs (-want +got):\n%s", got, diff)
	}
}
