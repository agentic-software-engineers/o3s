package proxy

import (
	"crypto/sha256"
	"net/http"
	"slices"
	"sync"
)

// pools keeps the transports of each entry that lets requests through, under the pins the entry holds its host to, so
// a connection carries only the requests the entry it was dialed under lets through. A request another entry lets
// through opens a connection of its own, and a pick that finds the entry's pins changed lets go of the transports of
// its former pins. The entries are named by the hosts and ranges the allowlist holds, which bounds the pools to those
// names, and the idle connections of an entry that went end after idleTimeout.
type pools struct {
	plain, secure, upgrade *http.Transport
	pins                   func(rule string) [][sha256.Size]byte

	mu      sync.Mutex
	byEntry map[string]*pool
}

// pool is the transports of one entry under the pins it held as they were made: plain web traffic, traffic over TLS,
// and an upgrade over TLS, which keeps to HTTP/1.1.
type pool struct {
	pins                   [][sha256.Size]byte
	plain, secure, upgrade *http.Transport
}

// of hands back the transports of the entry, made the first time a request the entry lets through asks and made again
// once the entry's pins change.
func (ps *pools) of(rule string) *pool {
	pins := ps.pins(rule)
	ps.mu.Lock()
	defer ps.mu.Unlock()
	held, ok := ps.byEntry[rule]
	// Take the entry's transports while its pins stand
	if ok && slices.Equal(held.pins, pins) {
		return held
	}
	// Let go of the transports of the entry's former pins
	if ok {
		held.closeIdle()
	}
	pl := &pool{pins: pins, plain: ps.plain.Clone(), secure: ps.secure.Clone(), upgrade: ps.upgrade.Clone()}
	// Check a pinned host's key on top of the roots
	if len(pins) > 0 {
		pl.secure, pl.upgrade = pinned(ps.secure, pins), pinned(ps.upgrade, pins)
	}
	ps.byEntry[rule] = pl
	return pl
}

// closeIdle lets go of the idle connections of every entry's transports.
func (ps *pools) closeIdle() {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	// Let go of each entry's transports in turn
	for _, pl := range ps.byEntry {
		pl.closeIdle()
	}
}

// closeIdle lets go of the idle connections of the entry's transports.
func (pl *pool) closeIdle() {
	pl.plain.CloseIdleConnections()
	pl.secure.CloseIdleConnections()
	pl.upgrade.CloseIdleConnections()
}

// plainByEntry sends a plain request over the plain transport of the entry its decision took.
type plainByEntry struct {
	pools *pools
}

// RoundTrip sends the request over its entry's plain transport, and refuses one no decision let through.
func (b plainByEntry) RoundTrip(r *http.Request) (*http.Response, error) {
	rule, ok := ruleOf(r.Context())
	// Refuse a request no decision let through
	if !ok {
		return nil, errUndecided
	}
	return b.pools.of(rule).plain.RoundTrip(r)
}
