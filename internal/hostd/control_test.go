package hostd_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// aMachineCA keeps a proxy's CA on the test's machine, as init leaves one, so a host process starts without making its
// own.
func aMachineCA(t *testing.T) {
	t.Helper()
	ca, _ := certtest.CA(t)
	dir := paths.Proxy()
	// Stop when the CA's folder fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("Setup: MkdirAll = %v", err)
	}
	// Stop when the CA stays unwritten
	if err := os.WriteFile(host.CAFile(dir), certtest.PEM(t, ca), 0o600); err != nil {
		t.Fatalf("Setup: WriteFile = %v", err)
	}
}

// aPlace settles a home's place in short folders of the test's own.
func aPlace(t *testing.T) hostd.Place {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", sockettest.Dir(t))
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))
	aMachineCA(t)
	p, err := hostd.PlaceOf(fixture.HomeName, t.TempDir())
	// Stop when the place fails to settle
	if err != nil {
		t.Fatalf("Setup: PlaceOf = %v", err)
	}
	return p
}

// controlled stands in for a host process: it holds the place's home and serves the control socket with the info until
// the test ends or a shutdown arrives, and hands back a channel that closes once it stops.
func controlled(t *testing.T, p hostd.Place, info hostd.Info) <-chan struct{} {
	t.Helper()
	return serveControl(t, p, info, true, nil, hostd.Controls{})
}

// serveControl stands in for a host process: it holds the place's home and serves the control socket with the info and
// the controls given until the test ends, a shutdown arrives where it obeys one, or ends closes, and hands back a channel
// that closes once it stops. It lets go of the home right after, the way a process that ends does.
func serveControl(t *testing.T, p hostd.Place, info hostd.Info, obey bool, ends <-chan struct{}, c hostd.Controls) <-chan struct{} {
	t.Helper()
	lock, err := hostd.TryLock(p.Lock())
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
	c.Stop = stop
	// Take a shutdown and stay where the server ignores it
	if !obey {
		c.Stop = func() {}
	}
	// End with the process the stand-in names, where it names one
	if ends != nil {
		go func() {
			<-ends
			stop()
		}()
	}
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
	return done
}

// The control socket answers with the process's version, pid and home.
func TestControlAnswersWithTheProcessInfo(t *testing.T) {
	p := aPlace(t)
	want := hostd.Info{Version: fixture.Version, PID: os.Getpid(), Home: fixture.HomeDir}
	controlled(t, p, want)

	got, err := hostd.GetInfo(t.Context(), p.Control())

	// Require the very info the process serves
	if diff := cmp.Diff(want, got); diff != "" || err != nil {
		t.Errorf("GetInfo = %v (-want +got):\n%s", err, diff)
	}
}

// A shutdown through the control socket ends the process.
func TestControlShutdownEndsTheProcess(t *testing.T) {
	p := aPlace(t)
	done := controlled(t, p, hostd.Info{Version: fixture.Version})

	err := hostd.Shutdown(t.Context(), p.Control())

	// Require the shutdown answered
	if err != nil {
		t.Fatalf("Shutdown = %v, want nil", err)
	}
	// Require the server gone soon after
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the control socket keeps serving after its shutdown")
	}
}

// A push through the control socket pushes the home's files and hands back how it went, and a process that pushes
// nothing says so.
func TestControlPushesTheHomesFiles(t *testing.T) {
	fail := errors.New(fixture.Message)
	pushes := 0
	results := []error{nil, fail}
	pushing := aPlace(t)
	serveControl(t, pushing, hostd.Info{Version: fixture.Version}, true, nil, hostd.Controls{Push: func(context.Context) error {
		err := results[pushes]
		pushes++
		return err
	}})
	idle := aPlace(t)
	controlled(t, idle, hostd.Info{Version: fixture.Version})

	landed := hostd.Push(t.Context(), pushing.Control())
	refused := hostd.Push(t.Context(), pushing.Control())
	none := hostd.Push(t.Context(), idle.Control())

	// Require the push that landed, the failure named, and a process without pushes saying so
	if landed != nil || refused == nil || !strings.Contains(refused.Error(), fixture.Message) || !errors.Is(none, hostd.ErrNoPush) || pushes != 2 {
		t.Errorf("Push = %v, %v, without pushes %v, pushed %d times, want nil, %q, %v and 2", landed, refused, none, pushes, fixture.Message, hostd.ErrNoPush)
	}
}

// Asking a home whose process is gone reports the failure.
func TestGetInfoReportsAMissingProcess(t *testing.T) {
	p := aPlace(t)

	_, err := hostd.GetInfo(t.Context(), p.Control())

	// Require the failure
	if err == nil {
		t.Error("GetInfo with no process = nil, want an error")
	}
}

// busy stands in for a host process that takes its time over a shutdown: it holds the place's home, serves the control
// socket with the info, and answers a shutdown once the hold returns, stopping right after.
func busy(t *testing.T, p hostd.Place, info hostd.Info, hold func()) {
	t.Helper()
	lock, err := hostd.TryLock(p.Lock())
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

// A shutdown waits for the answer of a process busy for longer than any question to it takes, for as long as the
// caller waits.
func TestShutdownWaitsForABusyProcessAsLongAsTheCallerDoes(t *testing.T) {
	p := aPlace(t)
	busy(t, p, hostd.Info{Version: fixture.Version}, func() { time.Sleep(4 * time.Second) })

	err := hostd.Shutdown(t.Context(), p.Control())

	// Require the answer the busy process gives
	if err != nil {
		t.Errorf("Shutdown = %v, want nil", err)
	}
}
