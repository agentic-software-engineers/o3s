package cagebridge

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// nameTimeout bounds how long a redirected connection takes to name its host.
const nameTimeout = 5 * time.Second

// recordHandshake is the first byte of a TLS handshake record.
const recordHandshake = 0x16

// errNamed ends a TLS handshake as soon as the ClientHello has named its server.
var errNamed = errors.New("server name read")

// Transparent carries every connection the listener takes, each redirected to it on its way out, through a tunnel the
// proxy socket opens to the host the connection names and the port it was aimed at, which port reads off it. A TLS
// connection names its host in its ClientHello and an HTTP request in its Host header. The bridge closes any other.
func Transparent(ctx context.Context, l net.Listener, sock string, port func(net.Conn) (int, error)) error {
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	// Take connections until the listener closes
	for {
		c, err := l.Accept()
		// Report a clean stop once the context ends, and any other failure as it is
		if err != nil {
			// Stop cleanly once the context ends
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		wg.Go(func() { redirect(ctx, c, sock, port) })
	}
}

// redirect names one connection's host, opens the tunnel to it and carries both ways until both directions end, or the
// context ends.
func redirect(ctx context.Context, c net.Conn, sock string, port func(net.Conn) (int, error)) {
	defer c.Close()
	p, err := port(c)
	// Close a connection whose destination fails to read
	if err != nil {
		return
	}
	_ = c.SetReadDeadline(time.Now().Add(nameTimeout))
	host, seen := name(ctx, c)
	_ = c.SetReadDeadline(time.Time{})
	// Close a connection whose first bytes name no host the bridge reads
	if host == "" {
		return
	}
	up, r, err := tunnel(ctx, sock, net.JoinHostPort(host, strconv.Itoa(p)), addressOf(c))
	// Close a connection whose tunnel the proxy turns away
	if err != nil {
		return
	}
	defer up.Close()
	stop := context.AfterFunc(ctx, func() { _ = c.Close(); _ = up.Close() })
	defer stop()
	relay.Pipe(&replayed{Conn: c, r: io.MultiReader(bytes.NewReader(seen), c)}, &replayed{Conn: up, r: r})
}

// name reads the host a connection's first bytes name, and hands back those bytes to send on.
func name(ctx context.Context, c net.Conn) (string, []byte) {
	var seen bytes.Buffer
	r := bufio.NewReader(io.TeeReader(c, &seen))
	first, err := r.Peek(1)
	// Leave a connection unnamed that ends before its first byte
	if err != nil {
		return "", seen.Bytes()
	}
	// Name a TLS connection by the server its ClientHello asks for
	if first[0] == recordHandshake {
		var host string
		_ = tls.Server(readOnly{r: r}, &tls.Config{
			GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
				host = h.ServerName
				return nil, errNamed
			},
		}).HandshakeContext(ctx)
		return host, seen.Bytes()
	}
	req, err := http.ReadRequest(r)
	// Leave a connection unnamed that speaks neither TLS nor HTTP
	if err != nil {
		return "", seen.Bytes()
	}
	_ = req.Body.Close()
	host := req.Host
	// Drop the port a Host header may carry, since the connection's own destination names it
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host, seen.Bytes()
}

// readOnly is a connection the TLS handshake reads the ClientHello from, and whose writes it drops, so the client hears
// the server's answer alone once its tunnel opens.
type readOnly struct {
	net.Conn
	r io.Reader
}

func (c readOnly) Read(p []byte) (int, error)     { return c.r.Read(p) }
func (readOnly) Write(p []byte) (int, error)      { return len(p), nil }
func (readOnly) SetDeadline(time.Time) error      { return nil }
func (readOnly) SetReadDeadline(time.Time) error  { return nil }
func (readOnly) SetWriteDeadline(time.Time) error { return nil }
func (readOnly) Close() error                     { return nil }

// replayed is a connection whose reads come first from what the bridge has already taken off it.
type replayed struct {
	net.Conn
	r io.Reader
}

func (c *replayed) Read(p []byte) (int, error) { return c.r.Read(p) }

// CloseWrite passes the end on as a half-close where the connection beneath allows it.
func (c *replayed) CloseWrite() error {
	// End the writing side alone where the connection allows it
	if cw, ok := c.Conn.(closeWriter); ok {
		return cw.CloseWrite()
	}
	return c.Close()
}
