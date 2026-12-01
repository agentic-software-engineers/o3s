//go:build unix

package relay_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// socketDir hands a test a short folder for sockets, since a socket's path has to fit the kernel's small limit.
func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "o3s") //nolint:usetesting // t.TempDir's long path outgrows a socket's path limit
	// Stop when the folder fails to appear
	if err != nil {
		t.Fatalf("Setup: MkdirTemp = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// socketTransport is a transport whose services listen on Unix sockets at paths it names.
type socketTransport interface {
	relay.Transport
	Path(relay.Service) string
}

// layouts lays out a socket transport's sockets in a folder, one way for each transport over Unix sockets.
var layouts = map[string]func(dir string) socketTransport{
	"one socket per service in a folder": func(dir string) socketTransport {
		return relay.Unix{Dir: dir}
	},
	"one socket per vsock port beside the VM's socket": func(dir string) socketTransport {
		return relay.VsockHost{Socket: filepath.Join(dir, filepath.Base(fixture.VsockSocket))}
	},
}

// Every socket transport keeps the transport contract.
func TestSocketTransportsHoldTheContract(t *testing.T) {
	// Check the behavior on each layout of sockets
	for name, layout := range layouts {
		t.Run(name, func(t *testing.T) {
			holdsTransportContract(t, func(t *testing.T) relay.Transport {
				t.Helper()
				return layout(socketDir(t))
			})
		})
	}
}

// Each service listens on a socket named after it in the transport's folder.
func TestUnixPathNamesTheService(t *testing.T) {
	u := relay.Unix{Dir: fixture.SocketDir}

	got := u.Path(relay.Proxy)

	// Require the socket to carry the service's name
	if want := filepath.Join(fixture.SocketDir, "proxy.sock"); got != want {
		t.Errorf("Path(%s) = %q, want %q", relay.Proxy, got, want)
	}
}

// Each service of a VM listens beside the VM's vsock socket, on a socket named after the service's vsock port.
func TestVsockHostPathNamesTheServicePort(t *testing.T) {
	v := relay.VsockHost{Socket: fixture.VsockSocket}

	got := v.Path(relay.DNS)

	// Require the socket to carry the service's vsock port
	if want := fmt.Sprintf("%s_%d", fixture.VsockSocket, relay.DNSPort); got != want {
		t.Errorf("Path(%s) = %q, want %q", relay.DNS, got, want)
	}
}

// A socket left behind by a listener that is gone gives way to a new listener.
func TestUnixListenRemovesAStaleSocket(t *testing.T) {
	// Check the behavior on each layout of sockets
	for name, layout := range layouts {
		t.Run(name, func(t *testing.T) {
			u := layout(socketDir(t))
			stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: u.Path(relay.DNS), Net: "unix"})
			// Stop when the stale socket fails to appear
			if err != nil {
				t.Fatalf("Setup: ListenUnix = %v", err)
			}
			stale.SetUnlinkOnClose(false)
			_ = stale.Close()

			l, err := u.Listen(relay.DNS)

			// Require the new listener to take the stale socket's place
			if err != nil {
				t.Fatalf("Listen(%s) over a stale socket = %v, want it listening", relay.DNS, err)
			}
			_ = l.Close()
		})
	}
}

// A socket another listener still serves is left alone and the new listener turned away.
func TestUnixListenRefusesALiveSocket(t *testing.T) {
	// Check the behavior on each layout of sockets
	for name, layout := range layouts {
		t.Run(name, func(t *testing.T) {
			u := layout(socketDir(t))
			first, err := u.Listen(relay.SSH)
			// Stop when the first listener fails to listen
			if err != nil {
				t.Fatalf("Setup: Listen(%s) = %v", relay.SSH, err)
			}
			t.Cleanup(func() { _ = first.Close() })

			_, err = u.Listen(relay.SSH)

			// Require the second listener to be refused
			if !errors.Is(err, relay.ErrSocketInUse) {
				t.Errorf("Listen(%s) twice = %v, want ErrSocketInUse", relay.SSH, err)
			}
		})
	}
}

// A folder whose socket path outgrows the kernel's limit is turned away before any socket is made.
func TestUnixListenRefusesALongPath(t *testing.T) {
	// Check the behavior on each layout of sockets
	for name, layout := range layouts {
		t.Run(name, func(t *testing.T) {
			u := layout(filepath.Join(socketDir(t), strings.Repeat("d", 120)))

			_, err := u.Listen(relay.Proxy)

			// Require the refusal to name the long path
			if !errors.Is(err, relay.ErrPathTooLong) {
				t.Errorf("Listen(%s) in a deep folder = %v, want ErrPathTooLong", relay.Proxy, err)
			}
		})
	}
}

// A service outside the relay's set stays free of a socket.
func TestUnixListenRefusesAnUnknownService(t *testing.T) {
	// Check the behavior on each layout of sockets
	for name, layout := range layouts {
		t.Run(name, func(t *testing.T) {
			u := layout(socketDir(t))

			_, err := u.Listen(relay.Service(fixture.AbsentName))

			// Require the refusal to name the unknown service
			if !errors.Is(err, relay.ErrUnknownService) {
				t.Errorf("Listen(%s) = %v, want ErrUnknownService", fixture.AbsentName, err)
			}
		})
	}
}

// A socket lets its owner and group alone connect.
func TestUnixListenOpensTheSocketToOwnerAndGroup(t *testing.T) {
	// Check the behavior on each layout of sockets
	for name, layout := range layouts {
		t.Run(name, func(t *testing.T) {
			u := layout(socketDir(t))
			l, err := u.Listen(relay.Proxy)
			// Stop when the service fails to listen
			if err != nil {
				t.Fatalf("Setup: Listen(%s) = %v", relay.Proxy, err)
			}
			t.Cleanup(func() { _ = l.Close() })

			info, err := os.Stat(u.Path(relay.Proxy))

			// Require the socket's mode to admit owner and group alone
			if err != nil || info.Mode().Perm() != 0o660 {
				t.Errorf("socket mode = %v, %v, want %v", info.Mode().Perm(), err, os.FileMode(0o660))
			}
		})
	}
}

// When the cage's end closes its writing side, the target reads to its end and its reply still comes back.
func TestRelayPassesAHalfClose(t *testing.T) {
	u := relay.Unix{Dir: socketDir(t)}
	var lc net.ListenConfig
	target, err := lc.Listen(t.Context(), "unix", filepath.Join(socketDir(t), "target.sock"))
	// Stop when the target fails to listen
	if err != nil {
		t.Fatalf("Setup: target Listen = %v", err)
	}
	t.Cleanup(func() { _ = target.Close() })
	go func() {
		c, err := target.Accept()
		// Leave the target idle while the connection stays away
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.ReadAll(c)
		_, _ = c.Write([]byte(fixture.Reply))
	}()
	r := relay.New(u)
	_ = r.Forward(relay.SSH, func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", target.Addr().String())
	})
	serving(t, r)
	c := dialing(t, u, relay.SSH)

	_, _ = c.Write([]byte(fixture.Message))
	_ = c.(*net.UnixConn).CloseWrite()
	got := readAll(t, c)

	// Require the reply sent after the half-close to arrive
	if got != fixture.Reply {
		t.Errorf("read after half-close %q, want %q", got, fixture.Reply)
	}
}

// When the cage's side removes the socket, the relay listens again and new connections get through.
func TestServeListensAgainAfterTheSocketGoes(t *testing.T) {
	// Check the behavior on each layout of sockets
	for name, layout := range layouts {
		t.Run(name, func(t *testing.T) {
			u := layout(socketDir(t))
			r := relay.New(u)
			_ = r.Handle(relay.Proxy, answering(fixture.Reply))
			serving(t, r)
			_ = dialing(t, u, relay.Proxy).Close()

			_ = os.Remove(u.Path(relay.Proxy))
			time.Sleep(50 * time.Millisecond)
			got := readAll(t, dialing(t, u, relay.Proxy))

			// Require a connection after the removal to be answered
			if got != fixture.Reply {
				t.Errorf("read after the socket went %q, want %q", got, fixture.Reply)
			}
		})
	}
}

// A socket carries the sticky bit, which keeps it through the runtime folder's periodic clean-ups.
func TestUnixListenKeepsTheSocketThroughCleanUps(t *testing.T) {
	// Check the behavior on each layout of sockets
	for name, layout := range layouts {
		t.Run(name, func(t *testing.T) {
			u := layout(socketDir(t))
			l, err := u.Listen(relay.DNS)
			// Stop when the service fails to listen
			if err != nil {
				t.Fatalf("Setup: Listen(%s) = %v", relay.DNS, err)
			}
			t.Cleanup(func() { _ = l.Close() })

			info, err := os.Stat(u.Path(relay.DNS))

			// Require the sticky bit on the socket
			if err != nil || info.Mode()&os.ModeSticky == 0 {
				t.Errorf("socket mode = %v, %v, want the sticky bit set", info.Mode(), err)
			}
		})
	}
}
