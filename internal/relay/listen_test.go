package relay_test

import (
	"net"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// A socket a crashed process left behind gives way to the new listener.
func TestListenReplacesAStaleSocket(t *testing.T) {
	p := filepath.Join(sockettest.Dir(t), "control.sock")
	var lc net.ListenConfig
	stale, err := lc.Listen(t.Context(), "unix", p)
	// Stop when the stale socket fails to appear
	if err != nil {
		t.Fatalf("Setup: Listen = %v", err)
	}
	stale.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = stale.Close()

	l, err := relay.Listen(p)

	// Require the new listener in the stale socket's place
	if err != nil {
		t.Fatalf("Listen over a stale socket = %v, want it listening", err)
	}
	_ = l.Close()
}
