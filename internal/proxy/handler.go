package proxy

import (
	"bufio"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
)

// Handler serves the tunnels to a host whose binding takes the port in one protocol: it ends the cage's TLS through
// the tunnel where the protocol runs over TLS, swaps the secret into the protocol's login, and carries the rest both
// ways.
type Handler interface {
	// Protocol names the protocol the handler serves, as a binding names it.
	Protocol() string
	// Serve carries one tunnel until it ends, and hands back a refusal it leaves the core to answer.
	Serve(ctx context.Context, t *Tunnel) error
	// Refuse tells the cage in the handler's own protocol why the proxy turned its tunnel away.
	Refuse(c net.Conn, e *refusal.Error)
}

// Tunnel is one tunnel the policy let through to a host with a secret, as its handler serves it: the cage's side, in
// the clear or inside the TLS the proxy ended, with the host and port it reaches.
type Tunnel struct {
	p        *Proxy
	to       tunnelTo
	protocol string
	own      *owned
	opening  *bufio.Reader
	conn     net.Conn
}

// openingWait is how long a tunnel waits for the cage's first bytes, which a client of a protocol that speaks first,
// as TLS does, sends at once. A cage still silent by then waits on a host that speaks first.
const openingWait = time.Second

// OpensWithTLS reports whether the cage opens the tunnel with a TLS record, within openingWait. The bytes it looks at
// stay for whoever serves the tunnel.
func (t *Tunnel) OpensWithTLS() bool {
	_ = t.own.SetReadDeadline(time.Now().Add(openingWait))
	b, _ := t.opening.Peek(3)
	_ = t.own.SetReadDeadline(time.Time{})
	return len(b) == 3 && b[0] == tlsHandshake && b[1] == 3 && b[2] <= 3
}

// tlsHandshake is the content type of a TLS record that carries a handshake, the record a TLS client opens with.
const tlsHandshake = 0x16

// Carry carries the tunnel untouched to the host, over the first of its outward addresses that answers, until both
// sides finish.
func (t *Tunnel) Carry(ctx context.Context) error {
	up, _, err := t.p.open(ctx, "tcp", t.to.host, strconv.Itoa(t.to.port), t.to.rule)
	// Hand back a host out of reach
	if err != nil {
		return err
	}
	defer up.Close()
	stop := context.AfterFunc(ctx, func() { _ = t.conn.Close(); _ = up.Close() })
	defer stop()
	var wg sync.WaitGroup
	wg.Go(func() { carry(up, t.conn) })
	carry(t.conn, up)
	wg.Wait()
	return nil
}

// Host is the host the tunnel reaches.
func (t *Tunnel) Host() string { return t.to.host }

// Port is the port of the host the tunnel reaches.
func (t *Tunnel) Port() int { return t.to.port }

// StartTLS ends the cage's TLS at the proxy with a certificate for the host, offering the protocols in order. A
// client that turns the certificate down has its source noted, so its later tunnels to the host reach the host itself.
func (t *Tunnel) StartTLS(ctx context.Context, protos ...string) error {
	p, host, source := t.p, t.to.host, t.to.source
	tc := tls.Server(t.conn, &tls.Config{
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return p.certs.forHost(host) },
		NextProtos:     protos,
		MinVersion:     tls.VersionTLS12,
	})
	hctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	err := tc.HandshakeContext(hctx)
	cancel()
	// Stop when the TLS handshake fails, noting a source whose client turned the certificate down
	if err != nil {
		p.log.Warn("handshake", "host", host, "err", err)
		// Hand the source's later tunnels to the host itself
		if source != "" && turnedDown(err) {
			p.declined.add(source, host)
			p.log.Info("tunnel", "host", host, "source", source, "reason", "the client trusts other CAs")
		}
		return err
	}
	t.conn = tc
	return nil
}

// covers reports whether a binding's ports take the port, every port where they are empty.
func covers(ports []int, port int) bool {
	return len(ports) == 0 || slices.Contains(ports, port)
}

// protocolOf names the protocol of a binding, HTTPS where it names none.
func protocolOf(sec Secret) string {
	return cmp.Or(sec.Protocol, config.HTTPS)
}

// ofProtocol keeps the bindings of the protocol.
func ofProtocol(secs []Secret, protocol string) []Secret {
	return slices.DeleteFunc(slices.Clone(secs), func(sec Secret) bool { return protocolOf(sec) != protocol })
}

// handlerFor hands back the handler for a tunnel: the one of the first protocol other than HTTPS whose binding takes
// the port, and the HTTPS handler for every other port of a host with a secret.
func (p *Proxy) handlerFor(t tunnelTo, secs []Secret) Handler {
	// Take the handler of the first binding of another protocol that takes the port
	for _, sec := range secs {
		// Hand the tunnel to the protocol whose binding takes its port, where the proxy serves it
		if h, ok := p.handlers[protocolOf(sec)]; ok && protocolOf(sec) != config.HTTPS && covers(sec.Ports, t.port) {
			return h
		}
	}
	return p.handlers[config.HTTPS]
}

// intercept opens a tunnel to a host with a secret and hands it to the handler for its port, which ends the cage's TLS
// through the tunnel, swaps the secret into the protocol's login and carries the rest. A refusal the handler hands
// back reaches the cage in the handler's own protocol.
func (p *Proxy) intercept(w http.ResponseWriter, to tunnelTo) {
	c, rw, err := http.NewResponseController(w).Hijack()
	// Give up when the server keeps the connection
	if err != nil {
		return
	}
	defer c.Close()
	_, _ = rw.WriteString("HTTP/1.1 200 Connection established\r\n\r\n")
	// Stop when the cage is gone before the tunnel opens
	if err := rw.Flush(); err != nil {
		return
	}
	h := p.handlerFor(to, p.secretsOf(to.rule))
	own := &owned{Conn: &buffered{Conn: c, r: rw.Reader}, closed: make(chan struct{})}
	t := &Tunnel{p: p, to: to, protocol: h.Protocol(), own: own, opening: rw.Reader, conn: own}
	err = h.Serve(p.ctx, t)
	// Answer a refusal in the handler's own protocol
	if e, ok := errors.AsType[*refusal.Error](err); ok {
		h.Refuse(t.conn, e)
		return
	}
	// Note how the tunnel ended where the handler names a failure
	if err != nil {
		p.log.Debug("tunnel", "host", to.host, "protocol", t.protocol, "err", err)
	}
}
