package sshagent_test

import (
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sshagent"
)

// A window holds until its end, keeps the later of two ends, and leaves the list once it closes.
func TestAWindowHoldsUntilItsEnd(t *testing.T) {
	now := fixture.Now
	w := sshagent.NewWindows(func() time.Time { return now })
	win := approval.Window{Key: fixture.Key, Namespace: fixture.Namespace}
	w.Open(win, fixture.InAnHour)
	w.Open(win, fixture.Now.Add(time.Minute))

	open := w.Holds(win)
	listed := w.List()
	now = fixture.InAnHour
	closed := w.Holds(win)

	// Require the window open for its later end, and closed at it
	if !open || closed || len(listed) != 1 || !listed[0].Until.Equal(fixture.InAnHour) || len(w.List()) != 0 {
		t.Errorf("open %v, listed %v, closed %v, want open until %v and gone after", open, listed, closed, fixture.InAnHour)
	}
}
