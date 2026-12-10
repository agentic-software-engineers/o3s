//go:build unix

package cagebridge_test

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/cagebridge"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// sourceProxy is a proxy on the socket that records the source each request names, and answers a CONNECT with a tunnel
// that closes at once.
func sourceProxy(t *testing.T, sock string, sources chan<- string) {
	t.Helper()
	unixServer(t, sock, func(c net.Conn) {
		req, err := http.ReadRequest(bufio.NewReader(c))
		// Stop when the request fails to parse
		if err != nil {
			return
		}
		sources <- req.Method + " " + req.Header.Get(relay.SourceHeader)
		_, _ = io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
	})
}

// proxied carries the listener's connections to the socket until the test ends, naming the source the function reads.
func proxied(t *testing.T, l net.Listener, sock string, from func(net.Conn) string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = cagebridge.Proxied(ctx, l, sock, from)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

// A redirected connection's tunnel names the container it comes from.
func TestTransparentNamesTheSource(t *testing.T) {
	sock := filepath.Join(sockettest.Dir(t), "proxy.sock")
	sources := make(chan string, 1)
	sourceProxy(t, sock, sources)
	l := loopback(t, "127.0.0.1")
	transparent(t, l, sock, 80)
	c := dial(t, l)

	_, _ = io.WriteString(c, "GET / HTTP/1.1\r\nHost: "+fixture.Host+"\r\n\r\n")

	// Require the tunnel to name the asker's address
	if got := <-sources; got != "CONNECT 127.0.0.1" {
		t.Errorf("tunnel = %q, want a CONNECT naming 127.0.0.1", got)
	}
}

// A tunnel asked for from inside a container names that container, and one from the cage itself names none.
func TestProxiedNamesTheSourceOfATunnel(t *testing.T) {
	tests := map[string]struct{ source, want string }{
		"from a container":     {fixture.Source, "CONNECT " + fixture.Source},
		"from the cage itself": {"", "CONNECT "},
	}
	// Ask from every source
	for label, tt := range tests {
		t.Run(label, func(t *testing.T) {
			sock := filepath.Join(sockettest.Dir(t), "proxy.sock")
			sources := make(chan string, 1)
			sourceProxy(t, sock, sources)
			l := loopback(t, "127.0.0.1")
			proxied(t, l, sock, func(net.Conn) string { return tt.source })
			c := dial(t, l)

			_, _ = io.WriteString(c, "CONNECT "+fixture.Host+":443 HTTP/1.1\r\nHost: "+fixture.Host+":443\r\n\r\n")

			// Require the source the tunnel names
			if got := <-sources; got != tt.want {
				t.Errorf("tunnel = %q, want %q", got, tt.want)
			}
		})
	}
}

// A plain request through the proxy port goes on as it is, whatever its source.
func TestProxiedLeavesAPlainRequestAsItIs(t *testing.T) {
	sock := filepath.Join(sockettest.Dir(t), "proxy.sock")
	sources := make(chan string, 1)
	sourceProxy(t, sock, sources)
	l := loopback(t, "127.0.0.1")
	proxied(t, l, sock, func(net.Conn) string { return fixture.Source })
	c := dial(t, l)

	_, _ = io.WriteString(c, "GET http://"+fixture.Host+"/ HTTP/1.1\r\nHost: "+fixture.Host+"\r\n\r\n")

	// Require the request without a source
	if got := <-sources; got != "GET " {
		t.Errorf("request = %q, want a GET naming no source", got)
	}
}

// The source of a connection is the asker's address off the loopback, and none on it.
func TestOutsideNamesAskersOffTheLoopback(t *testing.T) {
	tests := map[string]string{fixture.Source: fixture.Source, "127.0.0.1": "", "::1": ""}
	// Read every asker
	for ip, want := range tests {
		c := addrConn{remote: &net.TCPAddr{IP: net.ParseIP(ip), Port: 40000}}

		// Report a source that differs
		if got := cagebridge.Outside(c); got != want {
			t.Errorf("Outside(%s) = %q, want %q", ip, got, want)
		}
	}
}

// addrConn is a connection that reports the remote address given.
type addrConn struct {
	net.Conn
	remote net.Addr
}

func (c addrConn) RemoteAddr() net.Addr { return c.remote }
