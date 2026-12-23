package hostd

import (
	"context"
	"log/slog"
	"os"
	"strings"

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

// startAtBoot brings the home up and logs how the start went.
func startAtBoot(ctx context.Context, start func(context.Context) error, log *slog.Logger) {
	// Log a start that fails, with its cause
	if err := start(ctx); err != nil {
		log.Error("the home's start at boot failed", "err", err)
		return
	}
	log.Info("started the home at boot")
}
