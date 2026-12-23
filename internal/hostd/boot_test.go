//go:build unix

package hostd_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// served serves the home at the place with the options given until it answers, shuts it down, and returns once Serve
// has ended, every step it began ended with it.
func served(t *testing.T, p hostd.Place, o hostd.ServeOptions) {
	t.Helper()
	t.Setenv("O3S_SECRETS_DIR", sockettest.Dir(t))
	o.Version = fixture.Version
	// Drop the log where the test leaves it out
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	done := make(chan error, 1)
	go func() { done <- hostd.Serve(t.Context(), p, o) }()
	_ = answering(t, p)
	_ = hostd.Shutdown(t.Context(), p.Control())
	// Wait for the process to end
	select {
	case err := <-done:
		// Stop when the process ends with a failure
		if err != nil {
			t.Fatalf("Setup: Serve = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Setup: Serve keeps running after its shutdown")
	}
}

// startCounter counts the starts of the home the process asks for.
type startCounter struct{ n atomic.Int32 }

// start counts a start, which succeeds.
func (c *startCounter) start(context.Context) error {
	c.n.Add(1)
	return nil
}

// The process brings its home up once it answers, on its first start since the machine booted.
func TestServeStartsTheHomeOnItsFirstStartInABoot(t *testing.T) {
	p := aPlace(t)
	var c startCounter

	served(t, p, hostd.ServeOptions{Boot: fixture.BootID, Start: c.start})

	// Require one start
	if got := c.n.Load(); got != 1 {
		t.Errorf("starts = %d, want 1", got)
	}
}

// A process names the boot it starts in by the time it answers, so a later process of the same boot finds it named.
func TestServeNamesTheBootBeforeItAnswers(t *testing.T) {
	p := aPlace(t)
	t.Setenv("O3S_SECRETS_DIR", sockettest.Dir(t))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		<-done
	})
	go func() {
		defer close(done)
		_ = hostd.Serve(ctx, p, hostd.ServeOptions{Version: fixture.Version, Log: slog.New(slog.DiscardHandler), Boot: fixture.BootID})
	}()

	_ = answering(t, p)

	got, err := os.ReadFile(p.Boot())
	// Require the boot named in the place's boot file
	if err != nil || strings.TrimSpace(string(got)) != fixture.BootID {
		t.Errorf("boot file = %q, %v, want %q", got, err, fixture.BootID)
	}
}

// A process that starts again in the same boot leaves its home as it stands, the first start of the boot having had
// its turn, whether that one brought the home up or not.
func TestServeLeavesTheHomeOnALaterStartInTheSameBoot(t *testing.T) {
	p := aPlace(t)
	served(t, p, hostd.ServeOptions{Boot: fixture.BootID})
	var c startCounter

	served(t, p, hostd.ServeOptions{Boot: fixture.BootID, Start: c.start})

	// Require the home left as it stands
	if got := c.n.Load(); got != 0 {
		t.Errorf("starts = %d, want 0", got)
	}
}

// A system that names no boot leaves every home to the user's own start.
func TestServeLeavesTheHomeWhereTheSystemNamesNoBoot(t *testing.T) {
	p := aPlace(t)
	var c startCounter

	served(t, p, hostd.ServeOptions{Start: c.start})

	// Require the home left as it stands
	if got := c.n.Load(); got != 0 {
		t.Errorf("starts = %d, want 0", got)
	}
}

// The process logs a start of its home that fails, with its cause.
func TestServeLogsAStartThatFails(t *testing.T) {
	p := aPlace(t)
	var log lockedBuffer
	fail := func(context.Context) error { return errors.New(fixture.Message) }

	served(t, p, hostd.ServeOptions{Boot: fixture.BootID, Start: fail, Log: slog.New(slog.NewJSONHandler(&log, nil))})

	// Require the failure in the log, with its cause
	if got := log.String(); !strings.Contains(got, `"level":"ERROR"`) || !strings.Contains(got, fixture.Message) {
		t.Errorf("log = %s, want an error naming %q", got, fixture.Message)
	}
}

// flaky is a start that finds the engine out of reach on its first tries, and succeeds after them.
type flaky struct {
	tries, fails atomic.Int32
	started      chan struct{}
}

// start fails as an engine out of reach while tries remain, and reports the start that succeeds.
func (f *flaky) start(context.Context) error {
	// Find the engine out of reach on the first tries
	if f.tries.Add(1) <= f.fails.Load() {
		return fmt.Errorf("%w: %s", hostd.ErrNotReady, fixture.Message)
	}
	close(f.started)
	return nil
}

// A start that finds the engine out of reach tries again until the engine answers, and starts the home once.
func TestServeRetriesAStartUntilTheEngineAnswers(t *testing.T) {
	p := aPlace(t)
	t.Setenv("O3S_SECRETS_DIR", sockettest.Dir(t))
	f := &flaky{started: make(chan struct{})}
	f.fails.Store(2)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		<-done
	})

	go func() {
		defer close(done)
		_ = hostd.Serve(ctx, p, hostd.ServeOptions{Version: fixture.Version, Log: slog.New(slog.DiscardHandler), Boot: fixture.BootID, Start: f.start})
	}()

	// Require the start once the engine answers, after both tries that found it out of reach
	select {
	case <-f.started:
		// Report tries beyond the two failures and the start
		if got := f.tries.Load(); got != 3 {
			t.Errorf("tries = %d, want 3", got)
		}
	case <-time.After(time.Minute):
		t.Errorf("no start after %d tries, want one after 2 failures", f.tries.Load())
	}
}

// A start that fails for a cause other than an engine out of reach stays at its one try.
func TestServeTriesAFinalFailureOnce(t *testing.T) {
	p := aPlace(t)
	var tries atomic.Int32
	final := func(context.Context) error {
		tries.Add(1)
		return errors.New(fixture.Message)
	}

	served(t, p, hostd.ServeOptions{Boot: fixture.BootID, Start: final})

	// Require one try
	if got := tries.Load(); got != 1 {
		t.Errorf("tries = %d, want 1", got)
	}
}
