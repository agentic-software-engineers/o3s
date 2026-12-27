package clocktest_test

import (
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/clocktest"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A reading taken within a read's round trip stands on the clock that took the round trip, and a reading outside it
// stands off by its distance to the nearer end.
func TestOffMeasuresAReadingFromItsRoundTrip(t *testing.T) {
	before := fixture.Now
	after := before.Add(time.Second)
	for _, tc := range []struct {
		name string
		read time.Time
		want time.Duration
	}{
		{name: "at the start", read: before},
		{name: "in the middle", read: before.Add(time.Second / 2)},
		{name: "at the end", read: after},
		{name: "behind the start", read: before.Add(-time.Millisecond), want: -time.Millisecond},
		{name: "ahead of the end", read: after.Add(time.Millisecond), want: time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := clocktest.Off(before, after, tc.read)

			// Require the distance from the round trip
			if got != tc.want {
				t.Errorf("Off() = %v, want %v", got, tc.want)
			}
		})
	}
}
