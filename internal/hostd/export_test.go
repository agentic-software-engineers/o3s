package hostd

import (
	"context"
	"net"
	"testing"
)

// DialWith makes the control client reach every socket through the dial given until the test ends.
func DialWith(t *testing.T, d func(ctx context.Context, path string) (net.Conn, error)) {
	t.Helper()
	old := dial
	dial = d
	t.Cleanup(func() { dial = old })
}

// EndWith makes a stop end a process that stays through the end given until the test ends.
func EndWith(t *testing.T, e func(pid int)) {
	t.Helper()
	old := end
	end = e
	t.Cleanup(func() { end = old })
}
