package proxy

import (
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
