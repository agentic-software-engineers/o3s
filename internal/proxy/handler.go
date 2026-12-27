package proxy

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/refusal"
)

// HTTPS is the protocol of a binding that names none: requests over TLS, each carrying the secret in its sites.
const HTTPS = "https"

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
// the clear or inside the TLS the proxy ended, with the host and port it reaches and the bindings of its protocol.
type Tunnel struct {
	p        *Proxy
	to       tunnelTo
	protocol string
	own      *owned
	conn     net.Conn
}

// Host is the host the tunnel reaches.
func (t *Tunnel) Host() string { return t.to.host }

// Port is the port of the host the tunnel reaches.
func (t *Tunnel) Port() int { return t.to.port }

// Conn is the cage's side of the tunnel, inside the TLS the proxy ended once StartTLS has run.
func (t *Tunnel) Conn() net.Conn { return t.conn }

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

// Secrets hands back the bindings of the tunnel's protocol its host carries now, so a binding narrowed or taken off
// reaches the next login.
func (t *Tunnel) Secrets() []Secret {
	return ofProtocol(t.p.secretsOf(t.to.rule), t.protocol)
}

// Swap puts the secret of the binding that takes the tunnel's port where the marker stands in a login field, and names
// the secret it put in. A field without the marker stays as sent, and a marker the binding forbids is turned away
// with the rule it breaks.
func (t *Tunnel) Swap(field []byte) ([]byte, string, error) {
	marker := []byte(t.p.marker)
	secs := t.Secrets()
	// Leave a field as sent while it holds no marker or no binding takes one
	if len(marker) == 0 || !bytes.Contains(field, marker) || len(secs) == 0 {
		return field, "", nil
	}
	i := slices.IndexFunc(secs, func(sec Secret) bool { return covers(sec.Ports, t.to.port) })
	sec := secs[max(i, 0)]
	// Turn away a marker its binding forbids, naming the rule
	if rule := sec.loginRefusal(t.to.port, time.Now()); rule != "" {
		name := ruleName(sec.Name, rule)
		return nil, sec.Name, &refusal.Error{
			Addr:    net.JoinHostPort(t.to.host, strconv.Itoa(t.to.port)),
			Status:  http.StatusForbidden,
			Verdict: name,
			Reason:  fmt.Sprintf("o3s keeps %s from this tunnel to %s, as %s forbids it", sec.Name, t.to.host, name),
		}
	}
	return bytes.ReplaceAll(field, marker, []byte(sec.Value)), sec.Name, nil
}

// loginRefusal names the rule of a binding that forbids a login on a port: its end once it has come, or its ports. It
// is empty where the binding allows the login.
func (s Secret) loginRefusal(port int, now time.Time) string {
	// Name the first rule the login breaks
	switch {
	case !s.Until.IsZero() && !now.Before(s.Until):
		return "expires"
	case !covers(s.Ports, port):
		return "ports"
	}
	return ""
}

// covers reports whether a binding's ports take the port, every port where they are empty.
func covers(ports []int, port int) bool {
	return len(ports) == 0 || slices.Contains(ports, port)
}

// protocolOf names the protocol of a binding, HTTPS where it names none.
func protocolOf(sec Secret) string {
	return cmp.Or(sec.Protocol, HTTPS)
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
		if h, ok := p.handlers[protocolOf(sec)]; ok && protocolOf(sec) != HTTPS && covers(sec.Ports, t.port) {
			return h
		}
	}
	return p.handlers[HTTPS]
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
	t := &Tunnel{p: p, to: to, protocol: h.Protocol(), own: own, conn: own}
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
