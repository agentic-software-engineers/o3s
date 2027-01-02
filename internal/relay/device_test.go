//go:build unix

package relay_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// fakeDevice stands for a VM's vsock device on Unix sockets in a folder: the guest's side of each port the host listens
// on, and the guest's servers each connection into the VM reaches.
type fakeDevice struct {
	dir string
}

// guestSide is the socket on which the guest opens connections to a port on the host.
func (f fakeDevice) guestSide(port uint32) string {
	return filepath.Join(f.dir, fmt.Sprintf("host_%d", port))
}

// guestServer is the socket on which the guest serves a port.
func (f fakeDevice) guestServer(port uint32) string {
	return filepath.Join(f.dir, fmt.Sprintf("guest_%d", port))
}

// Listen takes the guest's connections to a port on the host.
func (f fakeDevice) Listen(port uint32) (net.Listener, error) {
	return (&net.ListenConfig{}).Listen(context.Background(), "unix", f.guestSide(port))
}

// Connect opens a connection to a port the guest serves.
func (f fakeDevice) Connect(ctx context.Context, port uint32) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", f.guestServer(port))
}

// aServedDevice serves a fake vsock device on a VM's socket until the test ends, and hands back the device and the
// transport that reaches it.
func aServedDevice(t *testing.T) (fakeDevice, relay.VsockHost) {
	t.Helper()
	dir := sockettest.Dir(t)
	d := fakeDevice{dir: dir}
	v := relay.VsockHost{Socket: filepath.Join(dir, filepath.Base(fixture.VsockSocket)), Wait: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- v.Serve(ctx, d) }()
	t.Cleanup(func() {
		cancel()
		// Report a device that fails to serve to its end
		if err := <-done; err != nil {
			t.Errorf("Serve() = %v, want a clean end", err)
		}
	})
	var dialer net.Dialer
	// Wait until the device takes connections on the VM's socket
	for {
		c, err := dialer.DialContext(t.Context(), "unix", v.Socket)
		// Hand the device over once its socket answers
		if err == nil {
			_ = c.Close()
			return d, v
		}
		time.Sleep(time.Millisecond)
	}
}

// aGuestEcho serves a port in the fake guest that sends each line back, until the test ends.
func aGuestEcho(t *testing.T, d fakeDevice, port uint32) {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", d.guestServer(port))
	// Stop when the guest's server fails to listen
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		// Send back each connection's line until the server closes
		for {
			c, err := l.Accept()
			// End once the server closes
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadString('\n')
			_, _ = io.WriteString(c, line)
			_ = c.Close()
		}
	}()
}

// A connection from the host asks the served device for a port in the guest and reaches the guest's server there.
func TestServeCarriesTheHostToTheGuestPort(t *testing.T) {
	d, v := aServedDevice(t)
	aGuestEcho(t, d, guestPort)

	c, err := v.Connect(t.Context(), guestPort)

	// Stop when the connection fails
	if err != nil {
		t.Fatalf("Connect() = %v", err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, fixture.Message+"\n")
	got, _ := bufio.NewReader(c).ReadString('\n')
	// Require the guest's echo of what the host sent
	if got != fixture.Message+"\n" {
		t.Errorf("echo = %q, want %q", got, fixture.Message+"\n")
	}
}

// A guest port the served device fails to reach reads as a closed port.
func TestServeHangsUpOnAnUnservedGuestPort(t *testing.T) {
	_, v := aServedDevice(t)

	_, err := v.Connect(t.Context(), guestPort)

	// Require the closed port named
	if !errors.Is(err, relay.ErrClosedPort) {
		t.Errorf("Connect() = %v, want ErrClosedPort", err)
	}
}

// A connection the guest opens to a service's port reaches the host's socket for that service.
func TestServeCarriesTheGuestToTheServiceSocket(t *testing.T) {
	d, v := aServedDevice(t)
	l, err := v.Listen(relay.Ready)
	// Stop when the host's socket fails to listen
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	defer l.Close()

	var dialer net.Dialer
	g, err := dialer.DialContext(t.Context(), "unix", d.guestSide(relay.ReadyPort))

	// Stop when the guest fails to reach the device
	if err != nil {
		t.Fatalf("dial the device = %v", err)
	}
	defer g.Close()
	_, _ = io.WriteString(g, fixture.Message+"\n")
	h, acceptErr := l.Accept()
	// Stop when the host fails to take the connection
	if acceptErr != nil {
		t.Fatalf("Accept() = %v", acceptErr)
	}
	defer h.Close()
	got, _ := bufio.NewReader(h).ReadString('\n')
	// Require the guest's line on the host's socket
	if got != fixture.Message+"\n" {
		t.Errorf("line on the host = %q, want %q", got, fixture.Message+"\n")
	}
}

// A served device ends once its context ends and removes its socket.
func TestServeEndsWithItsContext(t *testing.T) {
	dir := sockettest.Dir(t)
	v := relay.VsockHost{Socket: filepath.Join(dir, filepath.Base(fixture.VsockSocket))}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := v.Serve(ctx, fakeDevice{dir: dir})

	_, left := os.Stat(v.Socket)
	// Require a clean end with the VM's socket gone
	if err != nil || !errors.Is(left, os.ErrNotExist) {
		t.Errorf("Serve() = %v, socket %v, want a clean end and the socket gone", err, left)
	}
}

// watchedDevice is a fake vsock device that notes, for each port it listens on, whether the VM's socket answers yet.
type watchedDevice struct {
	fakeDevice
	socket string
	early  *[]uint32
}

// Listen notes a port taken while the VM's socket already answers, then takes the guest's connections to it.
func (w watchedDevice) Listen(port uint32) (net.Listener, error) {
	// Note a port whose listener comes after the VM's socket
	if _, err := os.Stat(w.socket); err == nil {
		*w.early = append(*w.early, port)
	}
	return w.fakeDevice.Listen(port)
}

// A served device takes the guest's connections on every service's port before its VM's socket answers, so a socket
// that answers stands for a device served in full.
func TestServeListensOnEveryServicePortBeforeTheVMSocket(t *testing.T) {
	dir := sockettest.Dir(t)
	v := relay.VsockHost{Socket: filepath.Join(dir, filepath.Base(fixture.VsockSocket))}
	var early []uint32
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := v.Serve(ctx, watchedDevice{dir: dir, socket: v.Socket, early: &early})

	// Require a clean end with no port taken after the VM's socket
	if err != nil || len(early) > 0 {
		t.Errorf("Serve() = %v, ports taken after the VM's socket %v, want a clean end and none", err, early)
	}
}

// stumbling is a fake vsock device whose every port hands back one failed connection before the guest's own, as the
// VM's framework hands back a connection that fails to arrive.
type stumbling struct {
	fakeDevice
}

// Listen takes the guest's connections to a port after one that fails.
func (s stumbling) Listen(port uint32) (net.Listener, error) {
	l, err := s.fakeDevice.Listen(port)
	// Hand back a port the fake refuses
	if err != nil {
		return nil, err
	}
	return &stumbled{Listener: l}, nil
}

// stumbled is a listener whose first connection fails to arrive.
type stumbled struct {
	net.Listener
	failed atomic.Bool
}

// Accept fails once, then takes the guest's connections.
func (s *stumbled) Accept() (net.Conn, error) {
	// Fail the first connection alone
	if !s.failed.Swap(true) {
		return nil, errors.New("the connection failed to arrive")
	}
	return s.Listener.Accept()
}

// A port whose connection fails to arrive keeps taking the guest's connections, as only a closed listener ends it.
func TestServeKeepsAPortThroughAFailedConnection(t *testing.T) {
	dir := sockettest.Dir(t)
	v := relay.VsockHost{Socket: filepath.Join(dir, filepath.Base(fixture.VsockSocket))}
	d := stumbling{fakeDevice{dir: dir}}
	l, err := v.Listen(relay.Ready)
	// Stop when the host's socket fails to listen
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	defer l.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- v.Serve(ctx, d) }()
	defer func() {
		cancel()
		// Report a device that fails to serve to its end
		if err := <-done; err != nil {
			t.Errorf("Serve() = %v, want a clean end", err)
		}
	}()
	var dialer net.Dialer
	var g net.Conn
	// Wait until the device takes the guest's connections on the port
	for g == nil {
		g, _ = dialer.DialContext(t.Context(), "unix", d.guestSide(relay.ReadyPort))
		time.Sleep(time.Millisecond)
	}
	defer g.Close()

	_, _ = io.WriteString(g, fixture.Message+"\n")
	_ = l.(interface{ SetDeadline(time.Time) error }).SetDeadline(time.Now().Add(5 * time.Second))
	h, err := l.Accept()

	// Stop when the host takes no connection after the failed one
	if err != nil {
		t.Fatalf("Accept() = %v, want the guest's connection", err)
	}
	defer h.Close()
	got, _ := bufio.NewReader(h).ReadString('\n')
	// Require the guest's line on the host's socket
	if got != fixture.Message+"\n" {
		t.Errorf("line on the host = %q, want %q", got, fixture.Message+"\n")
	}
}
