package proxy

import (
	"testing"
	"time"
)

// A declined source and host run out after their while, and other sources and hosts stay apart.
func TestDeclinedRunsOutAndKeepsSourcesApart(t *testing.T) {
	clock := time.Unix(0, 0)
	d := newDeclined(func() time.Time { return clock })
	d.add("198.51.100.2", "example.com")

	// Require the source and host kept, and every other pair apart
	if !d.has("198.51.100.2", "example.com") || d.has("198.51.100.3", "example.com") || d.has("198.51.100.2", "example.org") || d.has("", "example.com") {
		t.Errorf("has = the pair %v, other source %v, other host %v, no source %v, want only the pair",
			d.has("198.51.100.2", "example.com"), d.has("198.51.100.3", "example.com"), d.has("198.51.100.2", "example.org"), d.has("", "example.com"))
	}
	clock = clock.Add(declinedFor + time.Second)

	// Require the pair gone once its while runs out
	if d.has("198.51.100.2", "example.com") {
		t.Error("has after the while ran out = true, want false")
	}
}
