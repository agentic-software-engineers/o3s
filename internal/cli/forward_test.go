//go:build unix

package cli

import (
	"context"
	"errors"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// farEnd stands in for the host: it reads each connection to its end, hands what it read to the channel and answers
// with the reply.
func farEnd(t *testing.T) (string, <-chan string) {
	t.Helper()
	path := filepath.Join(sockettest.Dir(t), "host.sock")
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "unix", path)
	// Stop when the stand-in fails to listen
	if err != nil {
		t.Fatalf("Setup: Listen = %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	got := make(chan string, 4)
	go func() {
		// Answer every connection until the listener closes
		for {
			c, err := l.Accept()
			// Stop once the listener closes
			if err != nil {
				return
			}
			b, _ := io.ReadAll(c)
			got <- string(b)
			_, _ = io.WriteString(c, fixture.Reply)
			_ = c.Close()
		}
	}()
	return path, got
}

// forwarding runs the forward over the cage's folder with the dial until the test ends, and hands back the services the
// dial was asked for.
func forwarding(t *testing.T, cageDir string, routes map[relay.Service]relay.Service, dial func(context.Context) (net.Conn, error)) <-chan relay.Service {
	t.Helper()
	asked := make(chan relay.Service, 4)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- forward(ctx, cageDir, routes, func(ctx context.Context, s relay.Service) (net.Conn, error) {
			asked <- s
			return dial(ctx)
		})
	}()
	t.Cleanup(func() {
		cancel()
		// Report a forward that fails to stop cleanly
		if err := <-done; err != nil {
			t.Errorf("forward = %v, want a clean stop", err)
		}
	})
	return asked
}

// cageConn connects to the service's socket in the folder once the forward listens on it, as the cage does.
func cageConn(t *testing.T, dir string, s relay.Service) net.Conn {
	t.Helper()
	u := relay.Unix{Dir: dir}
	deadline := time.Now().Add(5 * time.Second)
	// Try again until the forward listens or the time runs out
	for {
		c, err := u.Dial(t.Context(), s)
		// Hand back the first connection that gets through
		if err == nil {
			t.Cleanup(func() { _ = c.Close() })
			_ = c.SetDeadline(time.Now().Add(5 * time.Second))
			return c
		}
		// Stop once the forward has had time enough to listen
		if time.Now().After(deadline) {
			t.Fatalf("Setup: Dial(%s) = %v", s, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A connection on each of the cage's sockets reaches the same service on the host, its end passes on, and the host's
// answer comes back.
func TestForwardCarriesTheCagesSocketsToTheHost(t *testing.T) {
	// Check each of the cage's sockets on its own
	for _, s := range []relay.Service{relay.Agent, relay.DNS, relay.Job, relay.Proxy} {
		t.Run(string(s), func(t *testing.T) {
			path, got := farEnd(t)
			cageDir := sockettest.Dir(t)
			asked := forwarding(t, cageDir, cageRoutes, func(ctx context.Context) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", path)
			})
			c := cageConn(t, cageDir, s)

			_, _ = io.WriteString(c, fixture.Host)
			_ = c.(*net.UnixConn).CloseWrite()
			answer, err := io.ReadAll(c)

			// Require the host to have read the cage's bytes to their end, for the service the socket names
			if sent := <-got; sent != fixture.Host || <-asked != s {
				t.Errorf("host read %q, want %q for %s", sent, fixture.Host, s)
			}
			// Require the host's answer back on the cage's connection
			if err != nil || string(answer) != fixture.Reply {
				t.Errorf("cage read %q, %v, want %q", answer, err, fixture.Reply)
			}
		})
	}
}

// A connection whose host stays out of reach ends at once, so the cage asks again.
func TestForwardEndsAConnectionTheHostRefuses(t *testing.T) {
	dir := sockettest.Dir(t)
	forwarding(t, dir, cageRoutes, func(context.Context) (net.Conn, error) { return nil, errors.New(fixture.Reply) })
	c := cageConn(t, dir, relay.Proxy)

	_, err := c.Read(make([]byte, 1))

	// Require the connection to end rather than wait
	if !errors.Is(err, io.EOF) {
		t.Errorf("read on a refused connection = %v, want EOF", err)
	}
}

// A connection on each of a host job's sockets, named as the cage's are, reaches the job's own service on the host.
func TestForwardCarriesAJobsSocketsToTheJobsServices(t *testing.T) {
	// Check each of the job's sockets on its own
	for s, want := range map[relay.Service]relay.Service{relay.DNS: relay.JobDNS, relay.Proxy: relay.JobProxy} {
		t.Run(string(s), func(t *testing.T) {
			path, got := farEnd(t)
			dir := sockettest.Dir(t)
			asked := forwarding(t, dir, jobRoutes, func(ctx context.Context) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", path)
			})
			c := cageConn(t, dir, s)

			_, _ = io.WriteString(c, fixture.Host)
			_ = c.(*net.UnixConn).CloseWrite()
			answer, err := io.ReadAll(c)

			// Require the host to have read the job's bytes on the job's service
			if sent, service := <-got, <-asked; sent != fixture.Host || service != want {
				t.Errorf("host read %q on %s, want %q on %s", sent, service, fixture.Host, want)
			}
			// Require the host's answer back on the job's connection
			if err != nil || string(answer) != fixture.Reply {
				t.Errorf("job read %q, %v, want %q", answer, err, fixture.Reply)
			}
		})
	}
}
