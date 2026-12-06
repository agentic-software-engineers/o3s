//go:build unix

package sshproxy_test

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sshproxy"
)

// A connection handed to SSH reaches it whole: SSH takes the connection itself and talks to the far side directly.
func TestHandGivesSSHTheConnection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "far.sock")
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", path)
	// Stop when the far side fails to listen
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		// End where the test closes the far side first
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.WriteString(c, fixture.Reply)
	}()
	conn, _ := (&net.Dialer{}).DialContext(t.Context(), "unix", path)
	pair, _ := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	proxyEnd, sshEnd := os.NewFile(uintptr(pair[0]), "proxy"), os.NewFile(uintptr(pair[1]), "ssh")
	defer proxyEnd.Close()
	defer sshEnd.Close()

	err = sshproxy.Hand(conn, proxyEnd)
	_ = conn.Close()

	buf, oob := make([]byte, 1), make([]byte, unix.CmsgSpace(4))
	_, oobn, _, _, recvErr := unix.Recvmsg(int(sshEnd.Fd()), buf, oob, 0)
	msgs, _ := unix.ParseSocketControlMessage(oob[:oobn])
	// Stop when SSH's end misses the connection
	if err != nil || recvErr != nil || len(msgs) != 1 {
		t.Fatalf("Hand() = %v, receive = %v, %d messages, want one connection", err, recvErr, len(msgs))
	}
	fds, _ := unix.ParseUnixRights(&msgs[0])
	received, _ := net.FileConn(os.NewFile(uintptr(fds[0]), "received"))
	defer received.Close()
	got, _ := io.ReadAll(received)
	// Require the far side's words on the connection SSH received
	if string(got) != fixture.Reply {
		t.Errorf("received connection read %q, want %q", got, fixture.Reply)
	}
}
