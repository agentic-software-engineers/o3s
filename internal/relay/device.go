//go:build unix

package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// maxRequest is the longest request for a guest port the VM's socket takes, a CONNECT line with the largest port.
const maxRequest = len("CONNECT 4294967295\n")

// errRequest reports a request on the VM's socket in another shape than a CONNECT line.
var errRequest = errors.New("the request names no guest port")

// Device is a VM's vsock device as the process that runs the VM reaches it, one port at a time.
type Device interface {
	// Listen takes the guest's connections to a port on the host.
	Listen(port uint32) (net.Listener, error)
	// Connect opens a connection to a port the guest serves.
	Connect(ctx context.Context, port uint32) (net.Conn, error)
}

// Serve lays a VM's vsock device out on the host's Unix sockets the way Cloud Hypervisor lays out its own, until the
// context ends. A connection on the VM's socket asks for a port in the guest and reaches it once the device takes it,
// and a connection the guest opens to a service's port reaches the socket beside the VM's for that port. The VM's
// socket appears last, so a socket that answers stands for a device served in full.
func (v VsockHost) Serve(ctx context.Context, d Device) error {
	var listeners []net.Listener
	var wg sync.WaitGroup
	// Carry the guest's connections on every service's port to the host's socket for that port
	for _, s := range services {
		port := vsockPorts[s]
		l, err := d.Listen(port)
		// Hand back a port the device refuses, ending what serves already
		if err != nil {
			closeAll(listeners)
			wg.Wait()
			return err
		}
		listeners = append(listeners, l)
		wg.Go(func() { accept(ctx, l, func(c net.Conn) { deliver(ctx, c, v.portPath(port)) }) })
	}
	host, err := Listen(v.Socket)
	// Hand back a socket that fails to appear, ending what serves already
	if err != nil {
		closeAll(listeners)
		wg.Wait()
		return err
	}
	listeners = append(listeners, host)
	wg.Go(func() { accept(ctx, host, func(c net.Conn) { reach(ctx, c, d) }) })
	<-ctx.Done()
	closeAll(listeners)
	wg.Wait()
	return nil
}

// accept hands each connection a listener takes to its own goroutine until the listener closes. A connection that
// fails to arrive leaves the listener taking the next one, after a wait that grows while the failures go on.
func accept(ctx context.Context, l net.Listener, handle func(net.Conn)) {
	var wait time.Duration
	// Take connections until the listener closes
	for {
		c, err := l.Accept()
		// End once the listener closes, or wait a growing while after a connection that fails to arrive
		if errors.Is(err, net.ErrClosed) {
			return
		} else if err != nil {
			wait = grow(wait)
			// End when the context ends while waiting
			if !pause(ctx, wait) {
				return
			}
			continue
		}
		wait = 0
		go handle(c)
	}
}

// closeAll closes every listener.
func closeAll(listeners []net.Listener) {
	// Close each listener in turn
	for _, l := range listeners {
		_ = l.Close()
	}
}

// reach reads the host's request for a guest port and carries the connection there once the device takes it,
// answering as Cloud Hypervisor does. A port the device fails to reach ends the connection unanswered.
func reach(ctx context.Context, c net.Conn, d Device) {
	defer c.Close()
	port, err := request(c)
	// Drop a request in another shape
	if err != nil {
		return
	}
	g, err := d.Connect(ctx, port)
	// Hang up on a port the guest leaves unserved
	if err != nil {
		return
	}
	defer g.Close()
	// Drop a host that leaves before the answer
	if _, err := fmt.Fprintf(c, "OK %d\n", port); err != nil {
		return
	}
	Pipe(c, g)
}

// request reads a CONNECT line one byte at a time, so the bytes behind it stay on the connection, and hands back the
// port it names.
func request(c net.Conn) (uint32, error) {
	var line []byte
	b := make([]byte, 1)
	// Read until the line ends or outgrows a request
	for len(line) < maxRequest {
		// Hand back a connection that ends before its line does
		if _, err := io.ReadFull(c, b); err != nil {
			return 0, err
		}
		// Read the port once the line ends
		if b[0] == '\n' {
			port, err := strconv.ParseUint(strings.TrimPrefix(string(line), "CONNECT "), 10, 32)
			// Turn away a line other than a CONNECT with its port
			if err != nil || !strings.HasPrefix(string(line), "CONNECT ") {
				return 0, fmt.Errorf("%w: %q", errRequest, line)
			}
			return uint32(port), nil
		}
		line = append(line, b[0])
	}
	return 0, fmt.Errorf("%w: %q", errRequest, line)
}

// deliver carries a connection from the guest to the host's socket for its port, and drops it where the host serves
// none there.
func deliver(ctx context.Context, c net.Conn, path string) {
	defer c.Close()
	var d net.Dialer
	h, err := d.DialContext(ctx, "unix", path)
	// Drop a connection whose port the host leaves unserved
	if err != nil {
		return
	}
	defer h.Close()
	Pipe(c, h)
}
