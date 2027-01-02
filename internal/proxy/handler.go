package proxy

import (
	"bufio"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"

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

// CarryAllButTLS reaches the host at once, under the tunnel's rule, and waits with no deadline for whichever side
// speaks first. A cage that opens with a TLS record has the connection to the host closed, and the tunnel reports true
// for the proxy to end that TLS itself. A cage that opens with anything else, or a host that speaks first or ends its
// side before it sends a byte, has the tunnel carried untouched until both sides finish, so a cage that waits on a
// greeting learns the host left. A cage that leaves before it sends a byte ends the tunnel.
func (t *Tunnel) CarryAllButTLS(ctx context.Context) (bool, error) {
	reach, cancel := context.WithCancel(ctx)
	defer cancel()
	dialed := make(chan struct{})
	var up net.Conn
	var dialErr error
	go func() {
		defer close(dialed)
		up, _, dialErr = t.p.open(reach, "tcp", t.to.host, strconv.Itoa(t.to.port), t.to.rule)
	}()
	stop := context.AfterFunc(ctx, func() { _ = t.conn.Close() })
	defer stop()
	cageSpoke := make(chan struct{})
	var first []byte
	go func() {
		defer close(cageSpoke)
		first = t.firstBytes()
	}()
	var hostSpoke chan struct{}
	var host *bufio.Reader
	// Wait until a side speaks, or the cage leaves
	for {
		select {
		case <-dialed:
			dialed = nil
			// Go on waiting on the cage alone where the host stays out of reach
			if dialErr != nil {
				continue
			}
			hostSpoke = make(chan struct{})
			host = bufio.NewReader(up)
			go func() {
				defer close(hostSpoke)
				_, _ = host.Peek(1)
			}()
		case <-cageSpoke:
			// Let go of the host where the cage opens with TLS or leaves silent
			if len(first) == 0 || opensWithTLS(first) {
				cancel()
				t.letGo(dialed, &up)
				return len(first) > 0, nil
			}
			// Wait for the host where the cage speaks first
			if dialed != nil {
				<-dialed
			}
			// Hand back a host out of reach
			if dialErr != nil {
				return false, dialErr
			}
			// Read the host through its reader once that reader's look is done, as the look may hold its first bytes
			if host == nil {
				host = bufio.NewReader(up)
				hostSpoke = make(chan struct{})
				close(hostSpoke)
			}
			return false, t.carry(ctx, up, host, cageSpoke, hostSpoke)
		case <-hostSpoke:
			return false, t.carry(ctx, up, host, cageSpoke, hostSpoke)
		}
	}
}

// firstBytes hands back the cage's first byte, or the first three where the first opens a TLS record, once they arrive,
// and none where the cage leaves first. The bytes stay for whoever serves the tunnel.
func (t *Tunnel) firstBytes() []byte {
	b, _ := t.opening.Peek(1)
	// Look further where the byte opens a TLS record
	if len(b) == 1 && b[0] == tlsHandshake {
		b, _ = t.opening.Peek(3)
	}
	return b
}

// opensWithTLS reports whether the bytes open a TLS record that carries a handshake.
func opensWithTLS(b []byte) bool {
	return len(b) == 3 && b[0] == tlsHandshake && b[1] == 3 && b[2] <= 3
}

// tlsHandshake is the content type of a TLS record that carries a handshake, the record a TLS client opens with.
const tlsHandshake = 0x16

// letGo closes the connection to the host, now where it is open and once it opens where the dial still runs.
func (t *Tunnel) letGo(dialed <-chan struct{}, up *net.Conn) {
	closeUp := func() {
		// Close a connection the dial opened, where it opened one
		if *up != nil {
			_ = (*up).Close()
		}
	}
	// Close the connection at once where the dial is done
	if dialed == nil {
		closeUp()
		return
	}
	go func() {
		<-dialed
		closeUp()
	}()
}

// carry carries the tunnel untouched to the host until both sides finish, reading each side once the look at its first
// bytes is done, and the host through the reader that holds them.
func (t *Tunnel) carry(ctx context.Context, up net.Conn, host io.Reader, cageSpoke, hostSpoke <-chan struct{}) error {
	defer up.Close()
	stop := context.AfterFunc(ctx, func() { _ = t.conn.Close(); _ = up.Close() })
	defer stop()
	var wg sync.WaitGroup
	wg.Go(func() {
		<-cageSpoke
		carry(up, t.conn)
	})
	<-hostSpoke
	carry(t.conn, host)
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
