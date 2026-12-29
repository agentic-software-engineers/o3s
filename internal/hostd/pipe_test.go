package hostd_test

import (
	"context"
	"net"
	"sync"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/hostd"
)

// pipeListener hands out the server's end of each in-memory connection the control client dials, so a test runs the
// control socket inside a synctest bubble, where every wait on it follows the bubble's clock.
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

// pipeAddr names the in-memory control socket.
type pipeAddr struct{}

// Network names the in-memory network.
func (pipeAddr) Network() string { return "pipe" }

// String names the in-memory control socket.
func (pipeAddr) String() string { return "control" }

// Accept hands back the next connection the client dials, until the listener closes.
func (l *pipeListener) Accept() (net.Conn, error) {
	// Hand back the next connection, or the close
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

// Close stops the listener taking connections.
func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

// Addr names the in-memory control socket.
func (l *pipeListener) Addr() net.Addr { return pipeAddr{} }

// inMemory makes the control client dial an in-memory listener until the test ends, and hands back the listener.
func inMemory(t *testing.T) net.Listener {
	t.Helper()
	l := &pipeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
	hostd.DialWith(t, func(ctx context.Context, _ string) (net.Conn, error) {
		client, server := net.Pipe()
		// Hand the server's end over, or give up once the dial or the listener ends
		select {
		case l.conns <- server:
			return client, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-l.closed:
			return nil, net.ErrClosed
		}
	})
	return l
}
