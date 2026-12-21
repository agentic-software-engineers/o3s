//go:build unix

package cagebridge_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/cagebridge"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// clientHello is the first record a TLS client sends for the name.
func clientHello(t *testing.T, name string) []byte {
	t.Helper()
	client, server := net.Pipe()
	defer server.Close()
	go func() {
		defer client.Close()
		_ = tls.Client(client, &tls.Config{ServerName: name, MinVersion: tls.VersionTLS12}).HandshakeContext(t.Context())
	}()
	_ = server.SetDeadline(time.Now().Add(10 * time.Second))
	header := make([]byte, 5)
	// Stop when the record's header fails to arrive
	if _, err := io.ReadFull(server, header); err != nil {
		t.Fatalf("Setup: read the ClientHello header = %v", err)
	}
	body := make([]byte, int(header[3])<<8|int(header[4]))
	// Stop when the record's body fails to arrive
	if _, err := io.ReadFull(server, body); err != nil {
		t.Fatalf("Setup: read the ClientHello body = %v", err)
	}
	return append(header, body...)
}

// echoProxy is a proxy on the socket that opens a tunnel for a CONNECT, records the target asked for, and sends the
// first size bytes it reads inside back.
func echoProxy(t *testing.T, sock string, target chan<- string, size int) {
	t.Helper()
	unixServer(t, sock, func(c net.Conn) {
		r := bufio.NewReader(c)
		req, err := http.ReadRequest(r)
		// Stop when the request fails to parse
		if err != nil {
			return
		}
		target <- req.Method + " " + req.Host
		_, _ = io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
		got := make([]byte, size)
		// Stop when the tunnel's bytes fall short
		if _, err := io.ReadFull(r, got); err != nil {
			return
		}
		_, _ = c.Write(got)
	})
}

// transparent serves the listener's connections through the socket until the test ends, each aimed at the port.
func transparent(t *testing.T, l net.Listener, sock string, port int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = cagebridge.Transparent(ctx, l, sock, func(net.Conn) (int, error) { return port, nil })
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

// A TLS connection tunnels to the name its ClientHello carries, at the port it was aimed at, with its bytes intact.
func TestTransparentTunnelsTLSToItsServerName(t *testing.T) {
	sock := filepath.Join(sockettest.Dir(t), "proxy.sock")
	hello := clientHello(t, fixture.Host)
	target := make(chan string, 1)
	echoProxy(t, sock, target, len(hello))
	l := loopback(t, "127.0.0.1")
	transparent(t, l, sock, 443)
	c := dial(t, l)

	_, _ = c.Write(hello)
	got := make([]byte, len(hello))
	_, err := io.ReadFull(c, got)

	// Require the tunnel to the server name and the ClientHello carried whole
	if err != nil || <-target != "CONNECT "+net.JoinHostPort(fixture.Host, "443") || !bytes.Equal(got, hello) {
		t.Errorf("TLS through the transparent port = %v, want the ClientHello carried to %s:443", err, fixture.Host)
	}
}

// A plain HTTP request tunnels to the host its Host header names, at the port it was aimed at.
func TestTransparentTunnelsHTTPToItsHost(t *testing.T) {
	sock := filepath.Join(sockettest.Dir(t), "proxy.sock")
	request := "GET / HTTP/1.1\r\nHost: " + fixture.Host + "\r\n\r\n"
	target := make(chan string, 1)
	echoProxy(t, sock, target, len(request))
	l := loopback(t, "127.0.0.1")
	transparent(t, l, sock, 80)
	c := dial(t, l)

	_, _ = io.WriteString(c, request)
	got := make([]byte, len(request))
	_, err := io.ReadFull(c, got)

	// Require the tunnel to the host and the request carried whole
	if err != nil || <-target != "CONNECT "+net.JoinHostPort(fixture.Host, "80") || string(got) != request {
		t.Errorf("HTTP through the transparent port = %v, %q, want the request carried to %s:80", err, got, fixture.Host)
	}
}

// A connection that names no host closes before the bridge asks the proxy for a tunnel.
func TestTransparentClosesAConnectionThatNamesNoHost(t *testing.T) {
	sock := filepath.Join(sockettest.Dir(t), "proxy.sock")
	target := make(chan string, 1)
	echoProxy(t, sock, target, 1)
	l := loopback(t, "127.0.0.1")
	transparent(t, l, sock, 22)
	c := dial(t, l)

	_, _ = io.WriteString(c, "SSH-2.0-OpenSSH_9.9\r\n")
	n, err := c.Read(make([]byte, 1))

	// Require the connection closed before any tunnel
	select {
	case got := <-target:
		t.Errorf("the proxy heard %q, want the connection closed first", got)
	default:
		// Require the read to end on the closed connection
		if n != 0 || err == nil {
			t.Errorf("Read = %d, %v, want the connection closed", n, err)
		}
	}
}

// A tunnel the proxy refuses closes the connection.
func TestTransparentClosesATunnelTheProxyRefuses(t *testing.T) {
	sock := filepath.Join(sockettest.Dir(t), "proxy.sock")
	unixServer(t, sock, func(c net.Conn) {
		_, _ = http.ReadRequest(bufio.NewReader(c))
		_, _ = io.WriteString(c, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n")
	})
	l := loopback(t, "127.0.0.1")
	transparent(t, l, sock, 443)
	c := dial(t, l)

	_, _ = c.Write(clientHello(t, fixture.RefusedName))
	n, err := c.Read(make([]byte, 1))

	// Require the connection closed
	if n != 0 || err == nil {
		t.Errorf("Read = %d, %v, want the connection closed", n, err)
	}
}
