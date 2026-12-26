//go:build integration && (linux || darwin || windows)

package vm_test

import (
	"context"
	"errors"
	"net"
	"runtime"
	"syscall"
	"testing"
	"time"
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
