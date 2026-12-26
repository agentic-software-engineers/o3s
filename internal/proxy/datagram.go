package proxy

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http/httpguts"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/capsule"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// masquePath is where RFC 9298's default URI template asks for UDP to a host and port.
const masquePath = "/.well-known/masque/udp/"

// datagramIdle is how long a UDP tunnel stays open while no datagram passes either way, as long as Linux keeps a UDP
// flow that answered in its connection tracking.
const datagramIdle = 2 * time.Minute

// asksForDatagrams reports a request for UDP to a host, an HTTP/1.1 upgrade to connect-udp on RFC 9298's path.
func asksForDatagrams(r *http.Request) bool {
	return r.Method == http.MethodGet && httpguts.HeaderValuesContainsToken(r.Header["Upgrade"], "connect-udp") && strings.HasPrefix(r.URL.Path, masquePath)
}

// datagramTarget reads the host and port from RFC 9298's path, each a segment of its own, and spells the host as the
// allowlist does.
func datagramTarget(u *url.URL) (string, int, error) {
	segments := strings.Split(strings.TrimSuffix(strings.TrimPrefix(u.EscapedPath(), masquePath), "/"), "/")
	// Turn away a path that names other than a host and a port
	if len(segments) != 2 {
		return "", 0, errBadTarget
	}
	host, err := url.PathUnescape(segments[0])
	// Turn away a host that fails to unescape
	if err != nil {
		return "", 0, errBadTarget
	}
	return target(net.JoinHostPort(host, segments[1]), 0)
}

// datagrams connects the cage to a host the allowlist opens to UDP, and carries each datagram both ways as a capsule
// until either side ends or no datagram passes for a while.
func (p *Proxy) datagrams(w http.ResponseWriter, r *http.Request) {
	host, port, err := datagramTarget(r.URL)
	// Turn away a request that names no host and port
	if err != nil {
		http.Error(w, "a request for UDP names its host and port as "+masquePath+"{host}/{port}/", http.StatusBadRequest)
		return
	}
	source := r.Header.Get(relay.SourceHeader)
	rule, ok := p.rule("udp", host, port)
	// Turn away a host the policy keeps closed to datagrams
	if !ok {
		v := audit.Listed(rule, ok)
		p.audit.Connect(source, "udp", host, port, "", v)
		refuse(w, v, host, port)
		return
	}
	// Turn away a host whose secret the proxy places in its streams, so its client falls back to them
	if len(p.secretsOf(rule)) > 0 {
		v := audit.Denied(audit.Sealed)
		p.audit.Connect(source, "udp", host, port, "", v)
		deny(w, v, http.StatusForbidden, fmt.Sprintf("o3s refused UDP to %s, whose secret the proxy places over TCP alone", net.JoinHostPort(host, strconv.Itoa(port))))
		return
	}
	up, addr, err := p.open(r.Context(), "udp", host, strconv.Itoa(port), rule)
	// Report a listed host whose addresses lead inward or stay out of reach
	if err != nil {
		p.audit.Connect(source, "udp", host, port, "", failed(rule, err))
		p.unreachable(w, r, err)
		return
	}
	p.audit.Connect(source, "udp", host, port, addr.String(), audit.Listed(rule, true))
	defer up.Close()
	c, rw, err := http.NewResponseController(w).Hijack()
	// Give up on a connection the server keeps
	if err != nil {
		return
	}
	defer c.Close()
	end := func() { _ = c.Close(); _ = up.Close() }
	stop := context.AfterFunc(p.ctx, end)
	defer stop()
	idle := time.AfterFunc(datagramIdle, end)
	defer idle.Stop()
	_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: connect-udp\r\nCapsule-Protocol: ?1\r\n\r\n")
	// Stop when the cage is gone before the tunnel opens
	if err := rw.Flush(); err != nil {
		return
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		defer end()
		// Send every datagram the cage writes, until the cage ends its side
		for {
			d, err := capsule.ReadDatagram(rw.Reader)
			// Stop once the cage ends its side or breaks a capsule
			if err != nil {
				return
			}
			idle.Reset(datagramIdle)
			_, _ = up.Write(d)
		}
	})
	b := make([]byte, capsule.MaxDatagram)
	// Hand every datagram the host answers with back to the cage, until either side ends
	for {
		n, err := up.Read(b)
		// Stop once the host's side ends or refuses the datagrams
		if err != nil {
			break
		}
		idle.Reset(datagramIdle)
		// Stop once the cage is gone
		if err := capsule.WriteDatagram(c, b[:n]); err != nil {
			break
		}
	}
	end()
	wg.Wait()
}
