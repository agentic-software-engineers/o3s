//go:build unix

package cagebridge_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/cagebridge"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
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
	reporting(t, l, sock, port, func(error) {})
}

// reporting serves the listener's connections through the socket until the test ends, each aimed at the port, and
// hands every refusal to report.
func reporting(t *testing.T, l net.Listener, sock string, port int, report func(error)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = cagebridge.Transparent(ctx, l, sock, func(net.Conn) (int, error) { return port, nil }, report)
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

// refusingProxy is a proxy on the socket that turns every request away with the status and the verdict, and gives
// the fixture's reason.
func refusingProxy(t *testing.T, sock string, status int, verdict string) {
	t.Helper()
	unixServer(t, sock, func(c net.Conn) {
		_, _ = http.ReadRequest(bufio.NewReader(c))
		_, _ = fmt.Fprintf(c, "HTTP/1.1 %d %s\r\n%s: %s\r\nContent-Length: %d\r\n\r\n%s", status, http.StatusText(status), refusal.Header, verdict, len(fixture.Refusal), fixture.Refusal)
	})
}

// handshake is the error a TLS client for the refused name meets through the connection.
func handshake(t *testing.T, c net.Conn) error {
	t.Helper()
	return tls.Client(c, &tls.Config{ServerName: fixture.RefusedName, MinVersion: tls.VersionTLS12}).HandshakeContext(t.Context())
}

// A TLS connection to a host the proxy turns away reads the access_denied alert.
func TestTransparentAnswersARefusedTLSTunnelWithAccessDenied(t *testing.T) {
	sock := filepath.Join(sockettest.Dir(t), "proxy.sock")
	refusingProxy(t, sock, http.StatusForbidden, audit.Unlisted)
	l := loopback(t, "127.0.0.1")
	transparent(t, l, sock, fixture.Port)
	c := dial(t, l)

	err := handshake(t, c)

	// Require the handshake ended by the alert
	if err == nil || !strings.Contains(err.Error(), "tls: access denied") {
		t.Errorf("handshake = %v, want the access_denied alert", err)
	}
}

// A TLS connection to a host the proxy fails to reach reads the internal_error alert.
func TestTransparentAnswersAnUnreachedTLSTunnelWithInternalError(t *testing.T) {
	sock := filepath.Join(sockettest.Dir(t), "proxy.sock")
	refusingProxy(t, sock, http.StatusBadGateway, refusal.Unreached)
	l := loopback(t, "127.0.0.1")
	transparent(t, l, sock, fixture.Port)
	c := dial(t, l)

	err := handshake(t, c)

	// Require the handshake ended by the alert
	if err == nil || !strings.Contains(err.Error(), "tls: internal error") {
		t.Errorf("handshake = %v, want the internal_error alert", err)
	}
}

// A plain HTTP request to a host the proxy turns away reads the proxy's own answer with its reason.
func TestTransparentHandsARefusedHTTPRequestTheProxysAnswer(t *testing.T) {
	sock := filepath.Join(sockettest.Dir(t), "proxy.sock")
	refusingProxy(t, sock, http.StatusForbidden, audit.Unlisted)
	l := loopback(t, "127.0.0.1")
	transparent(t, l, sock, 80)
	c := dial(t, l)

	_, _ = io.WriteString(c, "GET / HTTP/1.1\r\nHost: "+fixture.RefusedName+"\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)

	// Stop when no answer arrives
	if err != nil {
		t.Fatalf("ReadResponse = %v, want the proxy's answer", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	// Require the proxy's status and reason
	if resp.StatusCode != http.StatusForbidden || strings.TrimSpace(string(body)) != fixture.Refusal {
		t.Errorf("answer = %d %q, want %d %q", resp.StatusCode, body, http.StatusForbidden, fixture.Refusal)
	}
}

// Every tunnel the proxy turns away is reported with the proxy's reason.
func TestTransparentReportsARefusal(t *testing.T) {
	sock := filepath.Join(sockettest.Dir(t), "proxy.sock")
	refusingProxy(t, sock, http.StatusForbidden, audit.Unlisted)
	l := loopback(t, "127.0.0.1")
	reported := make(chan error, 1)
	reporting(t, l, sock, fixture.Port, func(err error) { reported <- err })
	c := dial(t, l)

	_ = handshake(t, c)
	err := <-reported

	// Require a refusal that carries the reason
	if !errors.Is(err, refusal.ErrRefused) || !strings.Contains(err.Error(), fixture.Refusal) {
		t.Errorf("reported %v, want the refusal with %q", err, fixture.Refusal)
	}
}
