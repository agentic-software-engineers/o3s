package stacktest

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// FailureLogsSetting names the folder a failing run keeps the logs of its homes in, for the workflow to upload.
const FailureLogsSetting = "O3S_FAILURE_LOGS"

// kept holds, per test, whether the logs of its failure are kept already.
var kept sync.Map

// keepLogsOnFailure collects the logs of a failing test's home with o3s cage logs, into a folder by the test's name in
// the folder the run names, once per test and while the home's stack still stands.
func keepLogsOnFailure(tb testing.TB, dir string) {
	tb.Helper()
	logs := os.Getenv(FailureLogsSetting)
	// Leave a passing test, a run that names no folder, or logs kept already as they are
	if _, done := kept.LoadOrStore(tb, true); done || !tb.Failed() || logs == "" {
		return
	}
	folder := filepath.Join(logs, strings.ReplaceAll(tb.Name(), "/", "-"))
	cmd := exec.CommandContext(context.WithoutCancel(tb.Context()), "o3s", "cage", "logs", folder) //nolint:gosec // the test runs the o3s it built, into the folder the run names
	cmd.Dir = dir
	// Note logs the command fails to collect in full
	if out, err := cmd.CombinedOutput(); err != nil {
		tb.Logf("o3s cage logs %s = %v\n%s", folder, err, out)
	}
}
