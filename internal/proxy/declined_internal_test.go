package proxy

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A declined source and host run out after their while, and other sources and hosts stay apart.
func TestDeclinedRunsOutAndKeepsSourcesApart(t *testing.T) {
	clock := time.Unix(0, 0)
	d := newDeclined(func() time.Time { return clock })
	d.add(fixture.Source, fixture.Host)

	// Require the source and host kept, and every other pair apart
	if !d.has(fixture.Source, fixture.Host) || d.has(fixture.OtherSource, fixture.Host) || d.has(fixture.Source, fixture.OtherHost) || d.has("", fixture.Host) {
		t.Errorf("has = the pair %v, other source %v, other host %v, no source %v, want only the pair",
			d.has(fixture.Source, fixture.Host), d.has(fixture.OtherSource, fixture.Host), d.has(fixture.Source, fixture.OtherHost), d.has("", fixture.Host))
	}
	clock = clock.Add(declinedFor + time.Second)

	// Require the pair gone once its while runs out
	if d.has(fixture.Source, fixture.Host) {
		t.Error("has after the while ran out = true, want false")
	}
}

// A client's refusal of the certificate counts in either form it reaches the proxy in, and other failures stay apart.
func TestTurnedDownReadsTheClientsRefusal(t *testing.T) {
	tests := map[string]struct {
		err  error
		want bool
	}{
		"the client's alert":                            {&net.OpError{Op: "remote error", Err: tls.AlertError(48)}, true},
		"an alert in the clear the proxy fails to open": {&net.OpError{Op: "local error", Err: tls.AlertError(20)}, true},
		"another alert from the client":                 {&net.OpError{Op: "remote error", Err: tls.AlertError(40)}, false},
		"a handshake that runs out of time":             {context.DeadlineExceeded, false},
	}
	// Read every failure
	for name, tt := range tests {
		// Report a verdict that differs
		if got := turnedDown(tt.err); got != tt.want {
			t.Errorf("%s: turnedDown(%v) = %v, want %v", name, tt.err, got, tt.want)
		}
	}
}
