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
