package clock

import (
	"time"

	"golang.org/x/sys/unix"
)

// Linux is the guest's system clock on Linux, which stepping takes the right to set the time.
type Linux struct{}

// Now reads the system clock.
func (Linux) Now() time.Time { return time.Now() }

// Set steps the system clock to a time.
func (Linux) Set(t time.Time) error {
	tv := unix.NsecToTimeval(t.UnixNano())
	return unix.Settimeofday(&tv)
}
