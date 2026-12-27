package proxy

import (
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"net/http"
	"slices"
)

// errUnpinned reports a host whose key matches none of its pins.
var errUnpinned = errors.New("the host's key matches none of its pins")

// tunnelTransports makes the transports of one tunnel to the host the entry lets through: the proxy's own, which
// check the host by the roots, or ones of the tunnel's own that take the host by the key its pins name.
func (p *Proxy) tunnelTransports(rule string) *tunnelTransports {
	tt := &tunnelTransports{plain: p.secure, upgrade: p.upgrade, byCert: map[string]http.RoundTripper{}}
	// Take a pinned host by its key alone, over transports the tunnel lets go of
	if pins := p.pinsOf(rule); len(pins) > 0 {
		tt.plain, tt.upgrade = pinned(p.secure, pins), pinned(p.upgrade, pins)
		tt.opened = append(tt.opened, tt.plain, tt.upgrade)
	}
	return tt
}

// pinsOf hands back the hashes of the keys the entry takes its host by, none where it trusts the roots.
func (p *Proxy) pinsOf(rule string) [][sha256.Size]byte {
	// Trust the roots while the proxy holds no pins
	if p.pins == nil {
		return nil
	}
	return p.pins(rule)
}

// pinned is a copy of the transport that takes a host by the key its pins name, in place of the roots and the name.
func pinned(t *http.Transport, pins [][sha256.Size]byte) *http.Transport {
	c := t.Clone()
	// Leave the chain and the name to the pins, which VerifyConnection checks on every handshake
	c.TLSClientConfig.InsecureSkipVerify = true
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
