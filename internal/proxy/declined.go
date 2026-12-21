package proxy

import (
	"crypto/tls"
	"errors"
	"net"
	"sync"
	"time"
)

// declinedFor is how long the proxy hands a source's tunnels to a host straight through, after the source's client
// turned the proxy's certificate for the host down.
const declinedFor = time.Hour

// maxDeclined bounds how many sources and hosts the proxy keeps in mind at once.
const maxDeclined = 4096

// turnedDownAlerts are the alerts a client sends when it trusts none of the CAs behind a certificate.
var turnedDownAlerts = map[string]bool{
	"tls: bad certificate":               true,
	"tls: unknown certificate":           true,
	"tls: unknown certificate authority": true,
}

// clearRefusal is how the handshake reports a client's refusal sent in the clear once the proxy reads sealed records.
const clearRefusal = "tls: bad record MAC"

// declined keeps in mind, for a while, the sources inside the cage whose clients turned the proxy's certificate for a
// host down.
type declined struct {
	mu    sync.Mutex
	until map[string]time.Time
	now   func() time.Time
}

// newDeclined starts an empty memory that reads the time from the clock given.
func newDeclined(now func() time.Time) *declined {
	return &declined{until: map[string]time.Time{}, now: now}
}

// key names one source's tunnels to one host.
func key(source, host string) string {
	return source + " " + host
}

// add keeps the source and the host in mind for a while, clearing what has run out first.
func (d *declined) add(source, host string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	// Clear every entry whose time has run out
	for k, until := range d.until {
		// Drop an entry past its time
		if now.After(until) {
			delete(d.until, k)
		}
	}
	// Keep the memory within its bound, taking a new entry only while there is room
	if len(d.until) < maxDeclined {
		d.until[key(source, host)] = now.Add(declinedFor)
	}
}

// has reports whether the source's client turned the proxy's certificate for the host down within the while kept.
func (d *declined) has(source, host string) bool {
	// Keep intercepting the cage's own tools, which trust the proxy
	if source == "" {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	until, ok := d.until[key(source, host)]
	return ok && d.now().Before(until)
}

// turnedDown reports whether a handshake failed on the client's own refusal of the CAs behind the proxy's certificate.
// The refusal arrives as the client's alert, or as a record in the clear the proxy fails to open.
func turnedDown(err error) bool {
	var op *net.OpError
	// Read the failure as the handshake names it
	if errors.As(err, &op) && op.Err != nil {
		// Take the alert the client sent or the record the proxy failed to open
		switch op.Op {
		case "remote error":
			return turnedDownAlerts[op.Err.Error()]
		case "local error":
			return op.Err.Error() == clearRefusal
		}
	}
	var alert tls.AlertError
	return errors.As(err, &alert) && turnedDownAlerts[alert.Error()]
}
