//go:build linux || darwin

package sshagent

import (
	"errors"
	"net"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// A socket whose peer runs as this user passes, and a connection that names no peer user is turned away.
func TestThePeerOfAnAgentRunsAsThisUser(t *testing.T) {
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "unix", filepath.Join(sockettest.Dir(t), "agent.sock"))
	// Stop when the socket fails to listen
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	tcp, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	// Stop when the port fails to listen
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = tcp.Close() })
	var d net.Dialer
	own, _ := d.DialContext(t.Context(), "unix", l.Addr().String())
	other, _ := d.DialContext(t.Context(), "tcp", tcp.Addr().String())
	t.Cleanup(func() { _ = own.Close(); _ = other.Close() })

	ownErr, otherErr := peerOwned(own), peerOwned(other)

	// Require the user's own socket through and the connection without a peer user turned away
	if ownErr != nil || !errors.Is(otherErr, ErrNotOwned) {
		t.Errorf("peerOwned = %v, %v, want nil and ErrNotOwned", ownErr, otherErr)
	}
}
