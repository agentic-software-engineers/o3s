package sshproxy_test

import (
	"bytes"
	"io"
	"net"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sshproxy"
)

// echoing listens on a local port and sends back every byte a connection writes, until the connection closes its side.
func echoing(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	// Stop where the test port stays shut
	if err != nil {
		t.Fatalf("Setup: listen = %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		c, err := l.Accept()
		// Stop once the listener closes
		if err != nil {
			return
		}
		_, _ = io.Copy(c, c)
		_ = c.Close()
	}()
	return l.Addr().String()
}

// A connection the proxy opened itself carries its input to the far side and what comes back to its output, until both
// sides end.
func TestCarryCarriesBothWays(t *testing.T) {
	addr := echoing(t)
	c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	// Stop where the far side stays out of reach
	if err != nil {
		t.Fatalf("Setup: dial = %v", err)
	}
	var out bytes.Buffer

	err = sshproxy.Carry(c, strings.NewReader(fixture.Reply), &out)

	// Require the reply the far side sent back
	if err != nil || out.String() != fixture.Reply {
		t.Errorf("Carry = %q, %v, want %q", out.String(), err, fixture.Reply)
	}
}
