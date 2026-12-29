package hostd

import (
	"context"
	"errors"
	"os"
	"time"
)

// ErrNoProcess reports a home that no host process holds.
var ErrNoProcess = errors.New("no host process holds this home")

// errStays reports a process that keeps the home after it was ended.
var errStays = errors.New("the host process keeps the home after it was ended")

// end ends the process with the pid, the way a test replaces with an end of its own.
var end = func(pid int) {
	// End the process where the system still knows it
	if proc, err := os.FindProcess(pid); err == nil {
		_ = proc.Kill()
	}
}

// Stop stops the process that holds the home, the way Ensure retires one of another version: it asks the process to
// go, gives it the window to let go of the home, and ends the process the home's hold names once the window closes.
// A busy process is thus never out of reach, and the context's end cuts the stop short and leaves the process be.
func Stop(ctx context.Context, p Place, gone time.Duration) error {
	// Name a home that no process holds
	if released(ctx, p, 0) {
		return ErrNoProcess
	}
	return stop(ctx, p, gone)
}

// stop asks the process to go and waits until it lets go of the home, within one window for the ask and the wait, and
// ends the process the home's hold names where it keeps the home past the window, unless the context ended first.
// The hold is the one source of the pid, so every caller ends the process that holds the home at that moment.
func stop(ctx context.Context, p Place, gone time.Duration) error {
	window, cancel := context.WithTimeout(ctx, gone)
	defer cancel()
	_ = Shutdown(window, p.Control())
	// Leave the process be once it lets go of the home within the window
	if released(window, p, gone) {
		return nil
	}
	// Leave the process be where the caller ended the stop
	if err := ctx.Err(); err != nil {
		return err
	}
	// End a process that stays past the window, keeping the one asking alive
	if pid := Holder(p.Lock()); pid > 0 && pid != os.Getpid() {
		end(pid)
	}
	// Name a process that keeps the home after its end
	if !released(ctx, p, gone) {
		return errStays
	}
	return nil
}
