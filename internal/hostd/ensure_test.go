package hostd_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// The user's service manager serves Ensure as its supervisor.
var _ hostd.Supervisor = supervise.Manager(nil)

// errRefused is the failure a stand-in manager hands back for a start the test refuses.
var errRefused = errors.New("refused")

// supervisor stands in for the user's service manager: it runs the place's process in-process at the version given,
// and counts how often it was asked.
type supervisor struct {
	t       *testing.T
	p       hostd.Place
	version string
	calls   atomic.Int32
	start   bool
	refuse  bool
}

// Start runs the stand-in process where the test lets it start, and refuses the start where the test asks.
func (s *supervisor) Start(context.Context) error {
	s.calls.Add(1)
	// Refuse the start where the test asks
	if s.refuse {
		return errRefused
	}
	// Run the stand-in where the test lets it
	if s.start {
		controlled(s.t, s.p, hostd.Info{Version: s.version, Home: fixture.HomeDir})
	}
	return nil
}

// ensuring is the options a test ensures a process with.
func ensuring(s *supervisor) hostd.EnsureOptions {
	return hostd.EnsureOptions{Version: fixture.Version, Supervisor: s, Ready: time.Second, Gone: time.Second, Attempts: 3}
}

// A home whose process is missing gets one started, and the started process answers.
func TestEnsureStartsAMissingProcess(t *testing.T) {
	p := aPlace(t)
	s := &supervisor{t: t, p: p, version: fixture.Version, start: true}

	info, err := hostd.Ensure(t.Context(), p, ensuring(s))

	// Require one start and the process's answer
	if err != nil || s.calls.Load() != 1 || info.Version != fixture.Version {
		t.Errorf("Ensure = %+v, %v after %d starts, want version %s after 1", info, err, s.calls.Load(), fixture.Version)
	}
}

// A home whose process runs at this version keeps it as the one process.
func TestEnsureKeepsARunningProcess(t *testing.T) {
	p := aPlace(t)
	controlled(t, p, hostd.Info{Version: fixture.Version})
	s := &supervisor{t: t, p: p, version: fixture.Version, start: true}

	_, err := hostd.Ensure(t.Context(), p, ensuring(s))

	// Require the running process kept
	if err != nil || s.calls.Load() != 0 {
		t.Errorf("Ensure = %v after %d starts, want nil after 0", err, s.calls.Load())
	}
}

// A process of another version is asked to stop, and one of this version takes its place.
func TestEnsureReplacesAnotherVersion(t *testing.T) {
	p := aPlace(t)
	old := controlled(t, p, hostd.Info{Version: fixture.NewerVersion})
	s := &supervisor{t: t, p: p, version: fixture.Version, start: true}

	info, err := hostd.Ensure(t.Context(), p, ensuring(s))

	// Require the old process gone
	select {
	case <-old:
	default:
		t.Error("the process of the other version keeps running")
	}
	// Require this version answering after one start
	if err != nil || info.Version != fixture.Version || s.calls.Load() != 1 {
		t.Errorf("Ensure = %+v, %v after %d starts, want version %s after 1", info, err, s.calls.Load(), fixture.Version)
	}
}

// A process that stays silent is started a bounded number of times, and the failure names its output.
func TestEnsureGivesUpAfterItsAttempts(t *testing.T) {
	p := aPlace(t)
	s := &supervisor{t: t, p: p}
	o := ensuring(s)
	o.Ready = 100 * time.Millisecond

	_, err := hostd.Ensure(t.Context(), p, o)

	// Require three starts and a failure that points at the output
	if !errors.Is(err, hostd.ErrUnready) || !strings.Contains(err.Error(), p.Crash()) || s.calls.Load() != 3 {
		t.Errorf("Ensure = %v after %d starts, want ErrUnready naming %s after 3", err, s.calls.Load(), p.Crash())
	}
}

// A manager that refuses the start is handed back as it is, with no second try.
func TestEnsureHandsBackARefusedStart(t *testing.T) {
	p := aPlace(t)
	s := &supervisor{t: t, p: p, refuse: true}

	_, err := hostd.Ensure(t.Context(), p, ensuring(s))

	// Require the manager's refusal after one start
	if !errors.Is(err, errRefused) || s.calls.Load() != 1 {
		t.Errorf("Ensure = %v after %d starts, want the refusal after 1", err, s.calls.Load())
	}
}
