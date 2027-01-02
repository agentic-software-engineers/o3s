//go:build unix

package hostd_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/sshagent"
)

// aKeySocket serves the control socket with the fixture's key bound to its host and commit signing, and no agent.
func aKeySocket(t *testing.T) hostd.Place {
	t.Helper()
	return aKeySocketFor(t, fixture.Fingerprint)
}

// aKeySocketFor serves the control socket with the key of the fingerprint bound to the fixture's host and commit
// signing, and no agent.
func aKeySocketFor(t *testing.T, fingerprint string) hostd.Place {
	t.Helper()
	p := aPlace(t)
	bound := []config.Key{{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fingerprint, Destinations: []string{fixture.SSHHost}, Namespaces: []string{fixture.Namespace}}}
	k := &hostd.Keys{
		Bound: func() []config.Key { return bound }, Agents: sshagent.NewAgents(""), Windows: sshagent.NewWindows(nil),
		Now: time.Now,
	}
	obeying(t, p, hostd.Info{Version: fixture.Version}, hostd.Controls{Keys: k})
	return p
}

// A window opened ahead of time by the key's name opens for its fingerprint and shows beside the key, which no agent
// holds.
func TestControlOpensAWindowAheadOfTime(t *testing.T) {
	p := aKeySocket(t)
	win := approval.Window{Key: fixture.Fingerprint, Namespace: fixture.Namespace}

	open, err := hostd.OpenWindow(t.Context(), p.Control(), approval.Window{Key: fixture.Key, Namespace: fixture.Namespace}, time.Hour)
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

	_, unknown := hostd.OpenWindow(t.Context(), p.Control(), approval.Window{Key: fixture.OtherFingerprint, Namespace: fixture.Namespace}, time.Hour)
	_, outside := hostd.OpenWindow(t.Context(), p.Control(), approval.Window{Key: fixture.Key, Destination: fixture.OtherSSHHost}, time.Hour)
	states, _ := hostd.KeyStates(t.Context(), p.Control())

	// Require both turned away and no window open
	if unknown == nil || outside == nil || len(states) != 1 || len(states[0].Windows) != 0 {
		t.Errorf("unknown %v, outside %v, states %+v, want both turned away and no window", unknown, outside, states)
	}
}

// Closing a key's windows closes every window open for its fingerprint.
func TestControlClosesAKeysWindows(t *testing.T) {
	p := aKeySocket(t)
	_, openErr := hostd.OpenWindow(t.Context(), p.Control(), approval.Window{Key: fixture.Key, Namespace: fixture.Namespace}, time.Hour)

	err := hostd.CloseWindows(t.Context(), p.Control(), fixture.Fingerprint)
	states, _ := hostd.KeyStates(t.Context(), p.Control())

	// Require the window gone
	if openErr != nil || err != nil || len(states) != 1 || len(states[0].Windows) != 0 {
		t.Errorf("OpenWindow = %v, CloseWindows = %v, states %+v, want the window closed", openErr, err, states)
	}
}

// A report that names anything but a socket of the user is turned away.
func TestControlTurnsAwayAReportOfNoSocket(t *testing.T) {
	p := aKeySocket(t)

	_, err := hostd.ReportAgent(t.Context(), p.Control(), hostd.Agent{Path: filepath.Join(t.TempDir(), "missing.sock")})

	// Require the report turned away
	if err == nil {
		t.Errorf("ReportAgent(missing) = nil, want it turned away")
	}
}

// aShellAgent serves an SSH agent that holds a fresh key on a socket of the user, the way a shell's agent holds one,
// and hands back its socket and the key's fingerprint.
func aShellAgent(t *testing.T) (string, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	// Stop when the key fails to make
	if err != nil {
		t.Fatalf("Setup: GenerateKey = %v", err)
	}
	ring := agent.NewKeyring()
	// Stop when the agent turns the key away
	if err := ring.Add(agent.AddedKey{PrivateKey: priv}); err != nil {
		t.Fatalf("Setup: Add = %v", err)
	}
	sock := filepath.Join(sockettest.Dir(t), "agent.sock")
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "unix", sock)
	// Stop when the socket fails to listen
	if err != nil {
		t.Fatalf("Setup: Listen = %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		// Serve each connection until the socket closes
		for {
			c, err := l.Accept()
			// End once the socket closes
			if err != nil {
				return
			}
			go func() {
				_ = agent.ServeAgent(ring, c)
				_ = c.Close()
			}()
		}
	}()
	key, err := ssh.NewPublicKey(pub)
	// Stop when the public half fails to read
	if err != nil {
		t.Fatalf("Setup: NewPublicKey = %v", err)
	}
	return sock, ssh.FingerprintSHA256(key)
}

// A report of the shell's agent answers with the keys the home binds, the keys the agent holds held in that same
// answer, and the host process keeps the agent for the requests after it.
func TestAReportAnswersWithTheKeysOfTheAgentItNames(t *testing.T) {
	sock, fingerprint := aShellAgent(t)
	p := aKeySocketFor(t, fingerprint)

	named, err := hostd.ReportAgent(t.Context(), p.Control(), hostd.Agent{Path: sock})
	later, laterErr := hostd.KeyStates(t.Context(), p.Control())

	// Stop when either answer fails
	if err != nil || laterErr != nil {
		t.Fatalf("ReportAgent() = %v, KeyStates() = %v", err, laterErr)
	}
	// Require the key held in both answers
	if len(named) != 1 || !named[0].Held || len(later) != 1 || !later[0].Held {
		t.Errorf("ReportAgent() = %+v, KeyStates() = %+v, want %s held in both", named, later, fingerprint)
	}
}
