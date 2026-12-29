package hostd_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
)

// holderPID is the pid the stand-in records as the holder of the home.
const holderPID = 4242

// gone is the window a stop gives the stand-in to let go of the home.
const gone = 5 * time.Second

// silent stands in for a host process inside a synctest bubble that holds the home under holderPID and takes a
// shutdown without ever answering it, until the test releases it, and lets go of the home once it is released. It
// hands back the release and a channel that closes once the stand-in has let go.
func silent(t *testing.T, p hostd.Place) (func(), <-chan struct{}) {
	t.Helper()
	lock, err := hostd.TryLock(p.Lock())
	// Stop when the home stays held
	if err != nil {
		t.Fatalf("Setup: TryLock = %v", err)
	}
	// Stop when the holder's pid fails to land
	if err := lock.Name(holderPID); err != nil {
		t.Fatalf("Setup: Name = %v", err)
	}
	l := inMemory(t)
	release := make(chan struct{})
	ctx, stop := context.WithCancel(context.Background())
	c := hostd.Controls{Stop: func() {
		<-release
		stop()
	}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = hostd.ServeControl(ctx, l, hostd.Info{Version: fixture.Version, PID: holderPID}, c, slog.New(slog.DiscardHandler))
		_ = lock.Release()
	}()
	return func() { close(release) }, done
}

// A stop asks the process to go, gives it one window to let go of the home, and ends the process the hold names once
// the window closes.
func TestStopEndsAProcessThatStaysSilentForOneWindow(t *testing.T) {
	p := aPlace(t)
	synctest.Test(t, func(t *testing.T) {
		release, done := silent(t, p)
		var ended int
		var after time.Duration
		start := time.Now()
		hostd.EndWith(t, func(pid int) {
			ended, after = pid, time.Since(start)
			release()
		})

		err := hostd.Stop(t.Context(), p, gone)
		<-done

		// Require the holder ended once one window closed, and the home free
		if err != nil || ended != holderPID || after != gone {
			t.Errorf("Stop = %v, ended pid %d after %v, want nil, pid %d after %v", err, ended, after, holderPID, gone)
		}
	})
}

// A stop that the user ends while the process stays silent leaves the process be.
func TestStopLeavesTheProcessBeOnceTheUserEndsIt(t *testing.T) {
	p := aPlace(t)
	synctest.Test(t, func(t *testing.T) {
		release, done := silent(t, p)
		ended := false
		hostd.EndWith(t, func(int) { ended = true })
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		err := hostd.Stop(ctx, p, gone)
		release()
		<-done

		// Require the user's end handed back and the process left be
		if !errors.Is(err, context.DeadlineExceeded) || ended {
			t.Errorf("Stop = %v, ended %t, want the context's end and the process left be", err, ended)
		}
	})
}

// A stop of a home that no process holds says so.
func TestStopNamesAHomeNoProcessHolds(t *testing.T) {
	p := aPlace(t)

	err := hostd.Stop(t.Context(), p, gone)

	// Require the missing process named
	if !errors.Is(err, hostd.ErrNoProcess) {
		t.Errorf("Stop = %v, want %v", err, hostd.ErrNoProcess)
	}
}
