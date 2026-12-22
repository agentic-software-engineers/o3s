// Package clock carries the host's wall clock into a home's VM, for a hypervisor that offers the guest no clock of
// its own: the host sends its time on an interval, and the guest steps its clock to it once the two drift apart.
package clock

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"time"
)

const (
	// Every is how often the host sends its wall clock.
	Every = 10 * time.Second
	// MaxDrift is how far the guest's clock may drift from the host's before the guest steps it.
	MaxDrift = 100 * time.Millisecond
)

// errUnbuilt marks the parts of the package that are yet to be built.
var errUnbuilt = errors.New("the clock is yet to be built")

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
func Send(context.Context, Clock, io.Writer) error {
	return errUnbuilt
}

// Keep dials the guest and sends it the host's wall clock, dialing again on the interval once a dial or a send fails,
// until the context ends.
func Keep(context.Context, Clock, func(context.Context) (net.Conn, error)) {}

// Follow reads the host's samples until the connection ends, and steps the guest's clock to each sample that drifts
// from it by more than the allowed drift.
func Follow(io.Reader, System, *slog.Logger) error {
	return errUnbuilt
}
