package restart_test

import (
	"encoding/json"
	"testing"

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
