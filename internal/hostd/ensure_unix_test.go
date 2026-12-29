//go:build unix

package hostd_test

import (
	"context"
	"log/slog"
	"os/exec"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// stubborn stands in for a host process that takes every shutdown and stays all the same, until the process it names
// ends.
func stubborn(t *testing.T, p hostd.Place, info hostd.Info, ends <-chan struct{}) {
	t.Helper()
	serveControl(t, p, info, false, ends, hostd.Controls{})
}

// sleeper starts a process that idles until the test ends, and hands back its pid and a channel that closes once it
// ends.
func sleeper(t *testing.T) (int, <-chan struct{}) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sleep", "60")
	// Stop when the process fails to start
	if err := cmd.Start(); err != nil {
		t.Fatalf("Setup: start sleep = %v", err)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = cmd.Wait()
	}()
	return cmd.Process.Pid, ended
}

// A process of another version that stops when asked is left to end itself.
func TestEnsureLetsAnObedientProcessEndItself(t *testing.T) {
	p := aPlace(t)
	pid, ended := sleeper(t)
	controlled(t, p, hostd.Info{Version: fixture.NewerVersion, PID: pid})
	s := &supervisor{t: t, p: p, version: fixture.Version, start: true}

	_, err := hostd.Ensure(t.Context(), p, ensuring(s))

	// Require the process behind the old pid untouched
	select {
	case <-ended:
		t.Errorf("Ensure = %v, and it ended the process that stopped when asked", err)
	case <-time.After(300 * time.Millisecond):
	}
}

// A process of another version that keeps answering after its shutdown is ended once the wait runs out.
func TestEnsureEndsAProcessThatStaysAfterItsShutdown(t *testing.T) {
	p := aPlace(t)
	pid, ended := sleeper(t)
	stubborn(t, p, hostd.Info{Version: fixture.NewerVersion, PID: pid}, ended)
	s := &supervisor{t: t, p: p, version: fixture.Version, start: true}
	o := ensuring(s)
	o.Gone = 200 * time.Millisecond

	info, err := hostd.Ensure(t.Context(), p, o)

	// Require the process behind the old pid ended
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the process that stayed after its shutdown keeps running")
	}
	// Require this version answering
	if err != nil || info.Version != fixture.Version {
		t.Errorf("Ensure = %+v, %v, want version %s", info, err, fixture.Version)
	}
}

// A process of another version that never answers its shutdown is ended once the wait for it to go runs out.
func TestEnsureEndsAProcessThatNeverAnswersItsShutdown(t *testing.T) {
	p := aPlace(t)
	pid, ended := sleeper(t)
	busy(t, p, hostd.Info{Version: fixture.NewerVersion, PID: pid}, func() { <-ended })
	s := &supervisor{t: t, p: p, version: fixture.Version, start: true}
	o := ensuring(s)
	o.Gone = 200 * time.Millisecond

	info, err := hostd.Ensure(t.Context(), p, o)

	// Require the process behind the old pid ended and this version answering
	select {
	case <-ended:
	default:
		t.Error("the process that never answered its shutdown keeps running")
	}
	// Require this version answering
	if err != nil || info.Version != fixture.Version {
		t.Errorf("Ensure = %+v, %v, want version %s", info, err, fixture.Version)
	}
}

// busy stands in for a host process that takes its time over a shutdown: it holds the place's home, serves the control
// socket with the info, and answers a shutdown once the hold returns, stopping right after.
func busy(t *testing.T, p hostd.Place, info hostd.Info, hold func()) {
	t.Helper()
	lock, err := hostd.TryLock(p.Lock(), info.PID)
	// Stop when the home stays held
	if err != nil {
		t.Fatalf("Setup: TryLock = %v", err)
	}
	l, err := relay.Listen(p.Control())
	// Stop when the control socket fails to listen
	if err != nil {
		t.Fatalf("Setup: Listen = %v", err)
	}
	ctx, stop := context.WithCancel(context.Background())
	c := hostd.Controls{Stop: func() {
		hold()
		stop()
	}}
	done := make(chan struct{})
	go func() {
		defer func() { _ = lock.Release() }()
		defer close(done)
		_ = hostd.ServeControl(ctx, l, info, c, slog.New(slog.DiscardHandler))
	}()
	t.Cleanup(func() {
		stop()
		<-done
	})
}
