//go:build unix

package hostd_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/sshagent"
)

// aKeySocket serves the control socket with the fixture's key bound to its host and commit signing, and no agent.
func aKeySocket(t *testing.T) hostd.Place {
	t.Helper()
	p := aPlace(t)
	bound := []config.Key{{Name: fixture.Key, Kind: config.KeySSH, Destinations: []string{fixture.SSHHost}, Namespaces: []string{fixture.Namespace}}}
	k := &hostd.Keys{
		Bound: func() []config.Key { return bound }, Agents: sshagent.NewAgents(""), Windows: sshagent.NewWindows(nil),
		Now: time.Now,
	}
	serveControl(t, p, hostd.Info{Version: fixture.Version}, true, nil, hostd.Controls{Keys: k})
	return p
}

// A window opened ahead of time shows beside its key, which no agent holds.
func TestControlOpensAWindowAheadOfTime(t *testing.T) {
	p := aKeySocket(t)
	win := approval.Window{Key: fixture.Key, Namespace: fixture.Namespace}

	open, err := hostd.OpenWindow(t.Context(), p.Control(), win, time.Hour)
	states, listErr := hostd.KeyStates(t.Context(), p.Control())

	// Stop when either answer fails
	if err != nil || listErr != nil {
		t.Fatalf("OpenWindow = %v, KeyStates = %v", err, listErr)
	}
	// Require the key unheld, with the one window it opened
	if len(states) != 1 || states[0].Held || len(states[0].Windows) != 1 || states[0].Windows[0].Window != win || !states[0].Windows[0].Until.Equal(open.Until) {
		t.Errorf("KeyStates = %+v, want %s unheld with its window in %s", states, fixture.Key, fixture.Namespace)
	}
}

// A window for a key the home binds nowhere, or outside the key's binding, stays closed.
func TestControlTurnsAwayAWindowOutsideTheBinding(t *testing.T) {
	p := aKeySocket(t)

	_, unknown := hostd.OpenWindow(t.Context(), p.Control(), approval.Window{Key: fixture.Fingerprint, Namespace: fixture.Namespace}, time.Hour)
	_, outside := hostd.OpenWindow(t.Context(), p.Control(), approval.Window{Key: fixture.Key, Destination: fixture.OtherSSHHost}, time.Hour)
	states, _ := hostd.KeyStates(t.Context(), p.Control())

	// Require both turned away and no window open
	if unknown == nil || outside == nil || len(states) != 1 || len(states[0].Windows) != 0 {
		t.Errorf("unknown %v, outside %v, states %+v, want both turned away and no window", unknown, outside, states)
	}
}

// A report that names anything but a socket of the user is turned away.
func TestControlTurnsAwayAReportOfNoSocket(t *testing.T) {
	p := aKeySocket(t)

	err := hostd.ReportAgent(t.Context(), p.Control(), filepath.Join(t.TempDir(), "missing.sock"))

	// Require the report turned away
	if err == nil {
		t.Errorf("ReportAgent(missing) = nil, want it turned away")
	}
}
