// Package clock carries the host's wall clock into a home's VM, for a hypervisor that offers the guest no clock of
// its own: the host sends its time on an interval, and the guest steps its clock to it once the two drift apart.
package clock

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"time"
)

const (
	// Every is how often the host sends its wall clock.
	Every = 10 * time.Second
	// MaxDrift is how far the guest's clock may drift from the host's before the guest steps it.
	MaxDrift = 100 * time.Millisecond
)

// Clock is the host's wall clock and the waits a sender takes between two samples.
type Clock interface {
	// Now reads the wall clock.
	Now() time.Time
	// After ends a wait once the duration passes.
	After(d time.Duration) <-chan time.Time
}

// System is the guest's system clock, which a follower reads and steps.
type System interface {
	// Now reads the system clock.
	Now() time.Time
	// Set steps the system clock to a time.
	Set(t time.Time) error
}

// Send writes the host's wall clock to a connection at once and again every interval, until the context ends or a
// write fails.
func Send(ctx context.Context, c Clock, w io.Writer) error {
	// Write a sample, then wait for the next, until the context ends or a write fails
	for {
		// Hand back a connection that fails to take the sample
		if _, err := io.WriteString(w, strconv.FormatInt(c.Now().UnixNano(), 10)+"\n"); err != nil {
			return err
		}
		// Wait for the interval to pass, or stop once the context ends
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.After(Every):
		}
	}
}

// Keep dials the guest and sends it the host's wall clock, dialing again on the interval once a dial or a send fails,
// until the context ends.
func Keep(ctx context.Context, c Clock, dial func(context.Context) (net.Conn, error)) {
	// Dial and send until the context ends
	for ctx.Err() == nil {
		conn, err := dial(ctx)
		// Send the clock over a connection the guest took, and close it once the send ends
		if err == nil {
			_ = Send(ctx, c, conn)
			_ = conn.Close()
		}
		// Wait for the interval before the next dial, or stop once the context ends
		select {
		case <-ctx.Done():
		case <-c.After(Every):
		}
	}
}

// Follow reads the host's samples until the connection ends, and steps the guest's clock to each sample that drifts
// from it by more than the allowed drift, logging each step where a log is given.
func Follow(r io.Reader, s System, log *slog.Logger) error {
	// Discard the log lines where no log is given
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	lines := bufio.NewScanner(r)
	// Take each sample in turn until the connection ends
	for lines.Scan() {
		nsec, err := strconv.ParseInt(lines.Text(), 10, 64)
		// Hand back a sample that names no time
		if err != nil {
			return fmt.Errorf("a sample of the host's clock: %w", err)
		}
		host := time.Unix(0, nsec)
		drift := host.Sub(s.Now())
		// Leave the clock alone within the allowed drift
		if drift.Abs() <= MaxDrift {
			continue
		}
		// Hand back a clock that fails to step
		if err := s.Set(host); err != nil {
			return fmt.Errorf("step the clock by %v: %w", drift, err)
		}
		log.Info("stepped the clock to the host's", "drift", drift)
	}
	return lines.Err()
}

// Serve takes the host's connections on a listener and follows the samples each one carries, logging each step where
// a log is given, until the context ends.
func Serve(ctx context.Context, l net.Listener, s System, log *slog.Logger) error {
	// Discard the log lines where no log is given
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	// Take each connection the host opens until the context ends
	for {
		conn, err := l.Accept()
		// End once the context closes the listener, and hand back any other failure
		if err != nil {
			// Read a listener the context closed as the end of the service
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go func() {
			defer conn.Close()
			// Log a connection whose samples fail to follow
			if err := Follow(conn, s, log); err != nil {
				log.Error("follow the host's clock", "err", err)
			}
		}()
	}
}

// Wall is the host's own wall clock.
type Wall struct{}

// Now reads the wall clock.
func (Wall) Now() time.Time { return time.Now() }

// After ends a wait once the duration passes.
func (Wall) After(d time.Duration) <-chan time.Time { return time.After(d) }
