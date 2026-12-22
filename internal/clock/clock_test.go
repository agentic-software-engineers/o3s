package clock_test

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/clock"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// fakeHost is the host's wall clock at a time the test sets, with waits that end when the test ticks them.
type fakeHost struct {
	now   chan time.Time
	waits chan time.Duration
	ticks chan time.Time
}

// aFakeHost makes a host clock that reads each time the test hands it in turn.
func aFakeHost() *fakeHost {
	return &fakeHost{now: make(chan time.Time, 4), waits: make(chan time.Duration, 4), ticks: make(chan time.Time)}
}

// Now reads the next time the test handed over.
func (h *fakeHost) Now() time.Time { return <-h.now }

// After records the wait and ends it once the test ticks.
func (h *fakeHost) After(d time.Duration) <-chan time.Time {
	h.waits <- d
	return h.ticks
}

// samples is a connection that hands each sample written to it to the test.
type samples chan string

// Write hands the sample to the test.
func (s samples) Write(p []byte) (int, error) {
	s <- string(p)
	return len(p), nil
}

// next takes the next value from a channel, and fails the test once the code under test returns before it arrives.
func next[T any](t *testing.T, c <-chan T, returned <-chan struct{}) T {
	t.Helper()
	// Take the value, or stop at a return that comes first
	select {
	case v := <-c:
		return v
	case <-returned:
		t.Fatal("returned before the value arrived")
	}
	var zero T
	return zero
}

// sample is the line a sender writes for a time.
func sample(t time.Time) string {
	return strconv.FormatInt(t.UnixNano(), 10) + "\n"
}

// A sender writes the host's wall clock at once and again on every tick of the interval, until the context ends.
func TestSendWritesTheWallClockOnEveryTick(t *testing.T) {
	host, out := aFakeHost(), make(samples, 4)
	ctx, cancel := context.WithCancel(t.Context())
	var err error
	sent := make(chan struct{})
	host.now <- fixture.Now
	host.now <- fixture.InAnHour

	go func() { err = clock.Send(ctx, host, out); close(sent) }()
	first, firstWait := next(t, out, sent), next(t, host.waits, sent)
	host.ticks <- fixture.InAnHour
	second, secondWait := next(t, out, sent), next(t, host.waits, sent)
	cancel()
	<-sent

	// Require the clock at once, then on the interval's tick, each wait the interval long
	if first != sample(fixture.Now) || second != sample(fixture.InAnHour) || firstWait != clock.Every || secondWait != clock.Every {
		t.Errorf("samples = %q, %q, waits %v, %v, want %q, %q and %v each", first, second, firstWait, secondWait, sample(fixture.Now), sample(fixture.InAnHour), clock.Every)
	}
	// Require the sender to stop with the context
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Send() = %v, want %v", err, context.Canceled)
	}
}

// A keeper dials the guest again on the interval after a dial fails, and sends the clock once a dial succeeds.
func TestKeepDialsAgainAfterAFailedDial(t *testing.T) {
	host := aFakeHost()
	ctx, cancel := context.WithCancel(t.Context())
	guest, ours := net.Pipe()
	dials := make(chan struct{}, 2)
	refused := errors.New("refused")
	dial := func(context.Context) (net.Conn, error) {
		dials <- struct{}{}
		// Refuse the first dial and take the next
		if len(dials) == 1 {
			return nil, refused
		}
		return ours, nil
	}
	kept := make(chan struct{})
	host.now <- fixture.Now

	go func() { clock.Keep(ctx, host, dial); close(kept) }()
	wait := next(t, host.waits, kept)
	host.ticks <- fixture.Now
	line := make([]byte, len(sample(fixture.Now)))
	_, readErr := guest.Read(line)
	cancel()
	<-kept

	// Require a wait of the interval after the refused dial, then the clock on the next connection
	if wait != clock.Every || readErr != nil || string(line) != sample(fixture.Now) || len(dials) != 2 {
		t.Errorf("wait %v, sample %q, %v after %d dials, want %v and %q after 2 dials", wait, line, readErr, len(dials), clock.Every, sample(fixture.Now))
	}
}

// fakeGuest is the guest's system clock at a fixed time, which records the time it is set to.
type fakeGuest struct {
	now time.Time
	set []time.Time
}

// Now reads the guest's clock.
func (g *fakeGuest) Now() time.Time { return g.now }

// Set records the time the clock is stepped to.
func (g *fakeGuest) Set(t time.Time) error {
	g.set = append(g.set, t)
	return nil
}

// A guest steps its clock to the host's where the two drift apart by more than the allowed drift, in either direction,
// and leaves it alone within it.
func TestFollowStepsPastTheAllowedDrift(t *testing.T) {
	tests := []struct {
		name  string
		drift time.Duration
		step  bool
	}{
		{name: "the host ahead past the drift", drift: clock.MaxDrift + time.Millisecond, step: true},
		{name: "the host behind past the drift", drift: -clock.MaxDrift - time.Millisecond, step: true},
		{name: "the host ahead within the drift", drift: clock.MaxDrift / 2},
		{name: "the host behind within the drift", drift: -clock.MaxDrift / 2},
		{name: "the clocks agree"},
	}
	// Follow one sample of each drift
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			guest := &fakeGuest{now: fixture.Now}
			host := fixture.Now.Add(tt.drift)

			err := clock.Follow(strings.NewReader(sample(host)), guest, nil)

			var want []time.Time
			// Expect the host's time where the drift asks for a step
			if tt.step {
				want = []time.Time{host}
			}
			// Require the step where the drift passes the allowed one, and none within it
			if err != nil || len(guest.set) != len(want) || (len(want) == 1 && !guest.set[0].Equal(want[0])) {
				t.Errorf("Follow() = %v, set %v, want %v", err, guest.set, want)
			}
		})
	}
}

// A guest turns away a sample that names no time.
func TestFollowTurnsAwayASampleWithoutATime(t *testing.T) {
	guest := &fakeGuest{now: fixture.Now}

	err := clock.Follow(strings.NewReader(fixture.Message+"\n"), guest, nil)

	// Require a failure and the clock left alone
	if err == nil || len(guest.set) != 0 {
		t.Errorf("Follow() = %v, set %v, want a failure and no step", err, guest.set)
	}
}

// A guest follows the samples of every connection the host opens on its listener, until the context ends.
func TestServeFollowsEachConnection(t *testing.T) {
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(sockettest.Dir(t), "clock.sock"))
	// Stop when the listener fails to appear
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	guest := &syncedGuest{now: fixture.Now, set: make(chan time.Time, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	served := make(chan error, 1)

	go func() { served <- clock.Serve(ctx, l, guest, nil) }()
	conn, dialErr := (&net.Dialer{}).DialContext(t.Context(), "unix", l.Addr().String())
	// Stop when the host fails to reach the guest
	if dialErr != nil {
		t.Fatalf("Dial() = %v", dialErr)
	}
	_, writeErr := conn.Write([]byte(sample(fixture.InAnHour)))
	set := <-guest.set
	_ = conn.Close()
	cancel()
	err = <-served

	// Require the step to the host's time and a clean end with the context
	if writeErr != nil || !set.Equal(fixture.InAnHour) || err != nil {
		t.Errorf("set %v after write %v, Serve() = %v, want %v and a clean end", set, writeErr, err, fixture.InAnHour)
	}
}

// syncedGuest is the guest's system clock at a fixed time, which hands each time it is set to over to the test.
type syncedGuest struct {
	now time.Time
	set chan time.Time
}

// Now reads the guest's clock.
func (g *syncedGuest) Now() time.Time { return g.now }

// Set hands the time the clock is stepped to over to the test.
func (g *syncedGuest) Set(t time.Time) error {
	g.set <- t
	return nil
}
