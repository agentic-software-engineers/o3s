//go:build e2e

package process_test

import (
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// pidPattern finds the pid in what o3s host status prints.
var pidPattern = regexp.MustCompile(`pid (\d+)`)

// hostPID asks the home's host process for its pid.
func hostPID(t *testing.T) (int, error) {
	t.Helper()
	out, err := stacktest.O3s(t, "host", "status")
	// Hand back a process that stays silent
	if err != nil {
		return 0, err
	}
	m := pidPattern.FindStringSubmatch(out)
	// Stop when the status names no pid
	if m == nil {
		t.Fatalf("o3s host status printed %q, want a pid", out)
	}
	pid, _ := strconv.Atoi(m[1])
	return pid, nil
}

// A host process killed outright comes back under the user's service manager, with no command run.
func TestAKilledHostProcessComesBack(t *testing.T) {
	killed, err := hostPID(t)
	// Stop when the home's process stays silent
	if err != nil {
		t.Fatalf("Setup: o3s host status = %v, want a running process", err)
	}
	proc, err := os.FindProcess(killed)
	// Stop when the process stays out of reach
	if err != nil {
		t.Fatalf("Setup: FindProcess(%d) = %v", killed, err)
	}

	// Stop when the process outlives the kill
	if err := proc.Kill(); err != nil {
		t.Fatalf("Kill(%d) = %v", killed, err)
	}

	deadline := time.Now().Add(time.Minute)
	// Ask again until a new process answers or the time runs out
	for {
		pid, err := hostPID(t)
		// Pass once a new process answers
		if err == nil && pid != killed {
			return
		}
		// Report a process that stays gone once the time runs out
		if time.Now().After(deadline) {
			t.Fatalf("o3s host status = pid %d, %v a minute after the kill, want a new process", pid, err)
		}
		time.Sleep(time.Second)
	}
}
