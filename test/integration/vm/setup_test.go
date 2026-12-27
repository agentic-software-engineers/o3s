//go:build integration && (linux || darwin || windows)

package vm_test

import (
	"context"
	"errors"
	"io"
	"net"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// refusing hands back a listen that refuses its first calls, as a port range the system keeps for itself does, and
// opens a real socket from then on.
func refusing[S any](t *testing.T, refusals int, open func(context.Context, string) (S, error)) func(string) (S, error) {
	t.Helper()
	return func(addr string) (S, error) {
		// Refuse the first calls, then open as the system does
		if refusals > 0 {
			refusals--
			var none S
			return none, syscall.EACCES
		}
		return open(t.Context(), addr)
	}
}

// datagramsAt opens a UDP socket at the address.
func datagramsAt(ctx context.Context, addr string) (net.PacketConn, error) {
	var lc net.ListenConfig
	return lc.ListenPacket(ctx, "udp", addr)
}

// streamsAt opens a TCP listener at the address.
func streamsAt(ctx context.Context, addr string) (net.Listener, error) {
	var lc net.ListenConfig
	return lc.Listen(ctx, "tcp", addr)
}

// A port refused for UDP gives way to a fresh port that opens for both kinds.
func TestOnePortMovesOnWhenItsDatagramSocketIsRefused(t *testing.T) {
	datagram := refusing(t, 2, datagramsAt)
	stream := refusing(t, 0, streamsAt)

	pc, l, err := onePort(datagram, stream)

	// Require both sockets on one port
	if err != nil {
		t.Fatalf("onePort() = %v, want both sockets", err)
	}
	t.Cleanup(func() { _ = pc.Close(); _ = l.Close() })
	// Require the two sockets to share their port
	if got, want := l.Addr().(*net.TCPAddr).Port, pc.LocalAddr().(*net.UDPAddr).Port; got != want {
		t.Errorf("onePort() = TCP %d and UDP %d, want one port", got, want)
	}
}

// A port refused for TCP gives way to a fresh port that opens for both kinds.
func TestOnePortMovesOnWhenItsStreamSocketIsRefused(t *testing.T) {
	datagram := refusing(t, 0, datagramsAt)
	stream := refusing(t, 2, streamsAt)

	pc, l, err := onePort(datagram, stream)

	// Require both sockets on one port
	if err != nil {
		t.Fatalf("onePort() = %v, want both sockets", err)
	}
	t.Cleanup(func() { _ = pc.Close(); _ = l.Close() })
	// Require the two sockets to share their port
	if got, want := l.Addr().(*net.TCPAddr).Port, pc.LocalAddr().(*net.UDPAddr).Port; got != want {
		t.Errorf("onePort() = TCP %d and UDP %d, want one port", got, want)
	}
}

// The system picks the port for TCP, steering clear of the ranges it keeps for itself, so a refusal of every TCP port
// it did not pick leaves the search unharmed.
func TestOnePortLetsTheSystemPickTheStreamPort(t *testing.T) {
	datagram := refusing(t, 0, datagramsAt)
	stream := func(addr string) (net.Listener, error) {
		_, port, err := net.SplitHostPort(addr)
		// Refuse every port the system did not pick, as a range it keeps for itself does
		if err != nil || port != "0" {
			return nil, syscall.EACCES
		}
		return streamsAt(t.Context(), addr)
	}

	pc, l, err := onePort(datagram, stream)

	// Require both sockets on one port
	if err != nil {
		t.Fatalf("onePort() = %v, want both sockets", err)
	}
	t.Cleanup(func() { _ = pc.Close(); _ = l.Close() })
	// Require the two sockets to share their port
	if got, want := pc.LocalAddr().(*net.UDPAddr).Port, l.Addr().(*net.TCPAddr).Port; got != want {
		t.Errorf("onePort() = UDP %d and TCP %d, want one port", got, want)
	}
}

// A system that refuses every port ends the search with the refusal after a bounded number of tries.
func TestOnePortGivesUpWithTheRefusal(t *testing.T) {
	datagram := refusing(t, 0, datagramsAt)
	stream := refusing(t, portTries, streamsAt)

	_, _, err := onePort(datagram, stream)

	// Require the refusal back once the tries run out
	if !errors.Is(err, syscall.EACCES) {
		t.Errorf("onePort() = %v, want %v", err, syscall.EACCES)
	}
}

// Stopping work that ended without returning, as a failed setup on its goroutine does, returns with an error.
func TestStoppingWorkThatEndedWithoutReturningReturns(t *testing.T) {
	stop := inBackground(func(context.Context) error {
		runtime.Goexit()
		return nil
	})

	stopped := make(chan error, 1)
	go func() { stopped <- stop() }()

	// Require stop to return with the early end, or fail once the wait runs out
	select {
	case err := <-stopped:
		// Require the early end in the error
		if !errors.Is(err, errEndedEarly) {
			t.Errorf("stop() = %v, want %v", err, errEndedEarly)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stop() is yet to return after 10s")
	}
}

// Stopping work that returns once it is canceled hands back what it returned.
func TestStoppingWorkHandsBackItsResult(t *testing.T) {
	stop := inBackground(func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	})

	err := stop()

	// Require the work's clean end
	if err != nil {
		t.Errorf("stop() = %v, want nil", err)
	}
}

// hanging is a driver whose commands run until their context ends, as a VM that stops answering does.
type hanging struct {
	vm.Driver
}

// Exec waits for the context's end and hands back its cause.
func (hanging) Exec(ctx context.Context, _ string, _ io.Reader, _, _ io.Writer, _ ...string) error {
	<-ctx.Done()
	return ctx.Err()
}

// stepLimit is how far ahead of a step the test's deadline stands where the step is to run into it.
const stepLimit = 50 * time.Millisecond

// A step under way when the test's deadline comes ends there, and the test names it as the step that stalled.
func TestAStepUnderWayAtTheDeadlineIsNamed(t *testing.T) {
	var named []string
	d := steps{Driver: hanging{}, deadline: time.Now().Add(stepLimit), stalled: func(step string) { named = append(named, step) }}

	err := d.Exec(t.Context(), fixture.VMName, nil, io.Discard, io.Discard, "true")

	// Require the step ended by the deadline and named
	if !errors.Is(err, context.DeadlineExceeded) || len(named) != 1 || named[0] != `Exec(["true"])` {
		t.Errorf("Exec() = %v, named %q, want %v and the step named", err, named, context.DeadlineExceeded)
	}
}

// A step that begins once the test's deadline has passed ends at once, and the test leaves it unnamed, since an
// earlier step stalled.
func TestAStepAfterTheDeadlineIsLeftUnnamed(t *testing.T) {
	var named []string
	d := steps{Driver: hanging{}, deadline: time.Now().Add(-stepLimit), stalled: func(step string) { named = append(named, step) }}

	err := d.Exec(t.Context(), fixture.VMName, nil, io.Discard, io.Discard, "true")

	// Require the step ended at once and left unnamed
	if !errors.Is(err, context.DeadlineExceeded) || len(named) != 0 {
		t.Errorf("Exec() = %v, named %q, want %v and no step named", err, named, context.DeadlineExceeded)
	}
}

// A test's steps end a tenth of the time left ahead of go test's deadline, which the test keeps to report the step and
// run its cleanups.
func TestTheStepsEndAheadOfGoTestsDeadline(t *testing.T) {
	now := time.Now()

	got := stepsDeadline(now.Add(10*time.Minute), true, now)

	// Require the deadline a tenth of the time left ahead
	if want := now.Add(9 * time.Minute); !got.Equal(want) {
		t.Errorf("stepsDeadline() = %v, want %v", got, want)
	}
}

// A run that gives go test no timeout leaves a test's steps unbounded, as for a debugging session.
func TestARunWithoutATimeoutLeavesTheStepsUnbounded(t *testing.T) {
	got := stepsDeadline(time.Time{}, false, time.Now())

	// Require no deadline
	if !got.IsZero() {
		t.Errorf("stepsDeadline() = %v, want none", got)
	}
}
