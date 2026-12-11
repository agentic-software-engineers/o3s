//go:build unix

package relay_test

import (
	"bufio"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// guestPort is the port in the VM a test connects to.
const guestPort = 22

// aVsockDevice stands for a VM's vsock device on its socket: it reads each connection's request and answers it as
// the test says, and hands back the transport that reaches it and the requests it took.
func aVsockDevice(t *testing.T, answer func(c net.Conn)) (relay.VsockHost, <-chan string) {
	t.Helper()
	socket := filepath.Join(sockettest.Dir(t), filepath.Base(fixture.VsockSocket))
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", socket)
	// Stop when the device's socket fails to appear
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	requests := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		// End where the test closes the device first
		if err != nil {
			return
		}
		defer c.Close()
		line, _ := bufio.NewReader(io.LimitReader(c, int64(len("CONNECT 65535\n")))).ReadString('\n')
		requests <- line
		answer(c)
	}()
	return relay.VsockHost{Socket: socket, Wait: 200 * time.Millisecond}, requests
}

// A connection asks the VM's vsock device for the guest's port and carries bytes both ways once the device takes it,
// the guest's first bytes arriving whole right behind the device's answer.
func TestConnectReachesTheGuestPort(t *testing.T) {
	v, requests := aVsockDevice(t, func(c net.Conn) {
		_, _ = io.WriteString(c, "OK 1073741824\n"+fixture.Reply)
		got, _ := bufio.NewReader(c).ReadString('\n')
		_, _ = io.WriteString(c, got)
	})

	c, err := v.Connect(t.Context(), guestPort)

	// Stop when the connection fails
	if err != nil {
		t.Fatalf("Connect() = %v", err)
	}
	defer c.Close()
	first := make([]byte, len(fixture.Reply))
	_, readErr := io.ReadFull(c, first)
	_, _ = io.WriteString(c, fixture.Message+"\n")
	echo, _ := bufio.NewReader(c).ReadString('\n')
	// Require the request, the guest's first bytes, and an echo of what the host sent
	if req := <-requests; req != "CONNECT 22\n" || readErr != nil || string(first) != fixture.Reply || echo != fixture.Message+"\n" {
		t.Errorf("request %q, first bytes %q (%v), echo %q, want CONNECT 22, %q and %q", req, first, readErr, echo, fixture.Reply, fixture.Message)
	}
}

// A guest port the VM leaves unserved reads as a closed port.
func TestConnectNamesAClosedPort(t *testing.T) {
	v, _ := aVsockDevice(t, func(net.Conn) {})

	_, err := v.Connect(t.Context(), guestPort)

	// Require the closed port named
	if !errors.Is(err, relay.ErrClosedPort) {
		t.Errorf("Connect() = %v, want ErrClosedPort", err)
	}
}

// A device that keeps silent leaves the connection to its wait.
func TestConnectEndsASilentWait(t *testing.T) {
	held := make(chan struct{})
	t.Cleanup(func() { close(held) })
	v, _ := aVsockDevice(t, func(net.Conn) { <-held })

	_, err := v.Connect(t.Context(), guestPort)

	// Require the wait to run out
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("Connect() = %v, want the wait run out", err)
	}
}

// A device that answers in words other than its acceptance reads as a refusal in its own words.
func TestConnectRefusesAnotherAnswer(t *testing.T) {
	v, _ := aVsockDevice(t, func(c net.Conn) { _, _ = io.WriteString(c, fixture.Reply+"\n") })

	_, err := v.Connect(t.Context(), guestPort)

	// Require a failure that carries the device's words
	if err == nil || !strings.Contains(err.Error(), fixture.Reply) {
		t.Errorf("Connect() = %v, want a failure naming %q", err, fixture.Reply)
	}
}
