//go:build linux || darwin

package sshagent_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sshagent"
)

// A reported path that is no socket is turned away, so a shell can point the host at nothing but an agent.
func TestAReportOfAFileIsTurnedAway(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.sock")
	_ = os.WriteFile(path, []byte(fixture.Reply), 0o600)

	err := sshagent.NewAgents("").Report(path)

	// Require the path turned away as no socket of the user
	if !errors.Is(err, sshagent.ErrNotOwned) {
		t.Errorf("Report(file) = %v, want ErrNotOwned", err)
	}
}

// The newest reported agent that answers signs, and a reported agent that is gone is passed over.
func TestTheNewestAgentThatAnswersLists(t *testing.T) {
	user := aUserAgent(t)
	gone := aUserAgent(t)
	a := sshagent.NewAgents("")
	_ = a.Report(user.sock)
	// Stop when the second agent is turned away
	if err := a.Report(gone.sock); err != nil {
		t.Fatalf("Setup: Report() = %v", err)
	}
	_ = os.Remove(gone.sock)

	keys := a.Keys(t.Context())

	// Require the key of the agent that still answers
	if len(keys) != 1 || keys[0].Comment != fixture.Key {
		t.Errorf("Keys() = %v, want the key of the agent that answers", keys)
	}
}

// The agents name the keys they hold by their fingerprints alone, the one name a binding takes a key by.
func TestTheAgentsNameTheirKeysByFingerprint(t *testing.T) {
	user := aUserAgent(t)

	got := sshagent.NewAgents(user.sock).Fingerprints(t.Context())

	// Require the key's fingerprint and not its comment
	if !got[user.fingerprint] || got[fixture.Key] {
		t.Errorf("Fingerprints() = %v, want %s alone", got, user.fingerprint)
	}
}
