package hostd_test

import (
	"os"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
)

// since is the time a command asks from for the names the firewall refused.
var since = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// The control socket hands back the names the firewall refused since the time a command asks from.
func TestControlAnswersWithTheRefusalsSinceATime(t *testing.T) {
	p := aPlace(t)
	refused := []blocked.Name{{Name: fixture.Host, Attempts: 1, LastSeen: since.Add(time.Second)}}
	obeying(t, p, hostd.Info{Version: fixture.Version, PID: os.Getpid()}, hostd.Controls{
		Refused: func(from time.Time) []blocked.Name {
			// Answer the time the command asks from alone
			if !from.Equal(since) {
				return nil
			}
			return refused
		},
	})

	got, err := hostd.Refused(t.Context(), p.Control(), since)

	// Require the names refused since the time asked
	if diff := cmp.Diff(refused, got); err != nil || diff != "" {
		t.Errorf("Refused() = %v (-want +got):\n%s", err, diff)
	}
}

// A host process that keeps no record of refusals turns the ask away.
func TestControlWithoutARecordTurnsTheRefusalsAway(t *testing.T) {
	p := aPlace(t)
	controlled(t, p, hostd.Info{Version: fixture.Version, PID: os.Getpid()})

	got, err := hostd.Refused(t.Context(), p.Control(), since)

	// Require the ask turned away
	if err == nil || got != nil {
		t.Errorf("Refused() = %v, %v, want an error", got, err)
	}
}
