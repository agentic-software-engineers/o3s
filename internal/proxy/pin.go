package proxy

import (
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"net/http"
	"slices"

	"github.com/agentic-software-engineers/o3s/internal/audit"
)

// errUnpinned reports a host whose key matches none of its pins.
var errUnpinned = errors.New("the host's key matches none of its pins")

// tunnelTransports makes the transports of one tunnel to the host the entry lets through: the proxy's own, which
// check the host by the roots, or ones of the tunnel's own that check the key its pins name as well.
func (p *Proxy) tunnelTransports(rule string) *tunnelTransports {
	tt := &tunnelTransports{plain: p.secure, upgrade: p.upgrade, byCert: map[string]http.RoundTripper{}}
	// Check a pinned host's key as well, over transports the tunnel lets go of
	if pins := p.pinsOf(rule); len(pins) > 0 {
		tt.plain, tt.upgrade = pinned(p.secure, pins), pinned(p.upgrade, pins)
		tt.opened = append(tt.opened, tt.plain, tt.upgrade)
	}
	return tt
}

// pinsOf hands back the hashes of the keys the entry holds its host to, none where the roots alone check it.
func (p *Proxy) pinsOf(rule string) [][sha256.Size]byte {
	// Leave the check to the roots while the proxy holds no pins
	if p.pins == nil {
		return nil
	}
	return p.pins(rule)
}

// pinned is a copy of the transport that checks the key of the host's certificate against its pins, on top of the
// chain, the name and the time the roots check, as a pin of RFC 7469 adds to them.
func pinned(t *http.Transport, pins [][sha256.Size]byte) *http.Transport {
	c := t.Clone()
	c.TLSClientConfig.VerifyConnection = verifyPins(pins)
	return c
}

// verifyPins checks that the key of the host's certificate is one the pins name, on every handshake, a resumed one
// as well.
func verifyPins(pins [][sha256.Size]byte) func(tls.ConnectionState) error {
	return func(cs tls.ConnectionState) error {
		// Take a host whose leaf certificate holds a pinned key
		if len(cs.PeerCertificates) > 0 && slices.Contains(pins, sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)) {
			return nil
		}
		return errUnpinned
	}
}

// refuseUnpinned answers a request whose host showed a key its pins leave out, naming the verdict, and records it.
func (p *Proxy) refuseUnpinned(w http.ResponseWriter, r *http.Request, t tunnelTo) {
	v := audit.Denied(audit.Unpinned)
	p.log.Warn("unpinned", "host", t.host)
	p.audit.Request(t.source, r.Method, urlOf(r, t.host, t.port), v, nil)
	deny(w, v, http.StatusBadGateway, "o3s refused "+t.host+", whose key matches none of its pins")
}
