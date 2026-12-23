package hostd

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// firstInBoot reports whether the process is the home's first since the machine booted, by the boot the file names, and
// names the current boot there. A system that names no boot leaves every start to the user.
func firstInBoot(file, boot string) bool {
	// Leave every start to the user where the system names no boot
	if boot == "" {
		return false
	}
	held, _ := os.ReadFile(file)
	_ = atomicfile.Write(file, []byte(boot+"\n"), 0o600)
	return strings.TrimSpace(string(held)) != boot
}

// ErrNotReady marks a start at boot that finds the home's engine or its VM's hypervisor out of reach yet, which the
// process tries again, since the user's manager starts apart from the system's services.
var ErrNotReady = errors.New("the home's engine is out of reach yet")

// startAtBoot brings the home up and logs how the start went. A start that finds the engine out of reach yet tries
// again, logging each such try, the wait doubling from pushTiming's Retry up to its MaxRetry, the pace a push into a
// VM that is down keeps, until the start succeeds, fails for another cause, or the context ends.
func startAtBoot(ctx context.Context, start func(context.Context) error, log *slog.Logger) {
	wait := pushTiming.Retry
	// Try the start until it succeeds, fails for good, or the context ends
	for {
		err := start(ctx)
		// Log the start that succeeds
		if err == nil {
			log.Info("started the home at boot")
			return
		}
		// Log a start that fails for good, with its cause
		if !errors.Is(err, ErrNotReady) || ctx.Err() != nil {
			log.Error("the home's start at boot failed", "err", err)
			return
		}
		log.Info("the home waits for its engine", "err", err, "retry", wait)
		t := time.NewTimer(wait)
		// Wait for the next try, or log the last cause once the context ends
		select {
		case <-ctx.Done():
			t.Stop()
			log.Error("the home's start at boot failed", "err", err)
			return
		case <-t.C:
		}
		wait = min(2*wait, pushTiming.MaxRetry)
	}
}
