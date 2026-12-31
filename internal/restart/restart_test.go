package restart_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/restart"
)

// A container the out-of-memory killer ended names OOMKilled as its reason, and one that ended in the ordinary way
// names none.
func TestReasonNamesAnOutOfMemoryEnd(t *testing.T) {
	// Check the reason of each way a container ends
	for _, tc := range []struct {
		name, state, want string
	}{
		{"out of memory", `{"Status":"exited","Running":false,"OOMKilled":true,"ExitCode":137}`, restart.OOMKilled},
		{"signal", `{"Status":"exited","Running":false,"OOMKilled":false,"ExitCode":137}`, ""},
		{"ordinary", `{"Status":"exited","Running":false,"OOMKilled":false,"ExitCode":0}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s restart.State
			// Stop when the state fails to parse
			if err := json.Unmarshal([]byte(tc.state), &s); err != nil {
				t.Fatalf("Setup: %v", err)
			}

			got := s.Reason()

			// Require the reason the state names
			if got != tc.want {
				t.Errorf("Reason() of %s = %q, want %q", tc.state, got, tc.want)
			}
		})
	}
}

// A container's start reads as the time it started and the runtime it runs under, as the engine names them.
func TestStartedReadsTheStartAndTheRuntime(t *testing.T) {
	bin := t.TempDir()
	// Stop when the fake stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\necho '2026-12-31T10:00:00.5Z sysbox-runc'\n"), 0o755); err != nil { //nolint:gosec // the test runs its fake
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("PATH", bin)

	got, err := restart.Started(t.Context(), "cage-id")

	want := restart.Start{At: time.Date(2026, 12, 31, 10, 0, 0, 500_000_000, time.UTC), Runtime: "sysbox-runc"}
	// Require the start and the runtime
	if err != nil || !got.At.Equal(want.At) || got.Runtime != want.Runtime {
		t.Errorf("Started() = %+v, %v, want %+v", got, err, want)
	}
}
