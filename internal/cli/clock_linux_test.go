package cli

import (
	"net"
	"testing"

	"github.com/mdlayher/vsock"
)

// from is a connection that came from a vsock context.
type from struct {
	net.Conn
	cid    uint32
	closed bool
}

// RemoteAddr names the context the connection came from.
func (c *from) RemoteAddr() net.Addr { return &vsock.Addr{ContextID: c.cid} }

// Close notes that the connection closed.
func (c *from) Close() error {
	c.closed = true
	return nil
}

// queued hands out its connections in turn.
type queued struct {
	net.Listener
	conns []net.Conn
}

// Accept hands out the next connection, and fails once none is left.
func (l *queued) Accept() (net.Conn, error) {
	// Fail once every connection went out
	if len(l.conns) == 0 {
		return nil, net.ErrClosed
	}
	c := l.conns[0]
	l.conns = l.conns[1:]
	return c, nil
}

// The clock's listener takes the host's connections alone and closes one from inside the VM, so no process in the VM
// sets its clock.
func TestTheClockListenerTakesTheHostAlone(t *testing.T) {
	local, host := &from{cid: vsock.Local}, &from{cid: vsock.Host}
	l := hostOnly{Listener: &queued{conns: []net.Conn{local, host}}}

	got, err := l.Accept()

	// Require the host's connection, with the local one closed on the way
	if err != nil || got != host || !local.closed {
		t.Errorf("Accept() = %v, %v with the local one closed %v, want the host's", got, err, local.closed)
	}
}
