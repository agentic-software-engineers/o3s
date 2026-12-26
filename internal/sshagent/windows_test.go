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

// Closing a key's windows closes every window it holds, and leaves the windows of other keys open.
func TestClosingAKeyClosesItsWindows(t *testing.T) {
	w := sshagent.NewWindows(func() time.Time { return fixture.Now })
	other := approval.Window{Key: fixture.OtherFingerprint, Namespace: fixture.Namespace}
	w.Open(approval.Window{Key: fixture.Fingerprint, Namespace: fixture.Namespace}, fixture.InAnHour)
	w.Open(approval.Window{Key: fixture.Fingerprint, Destination: fixture.SSHHost}, fixture.InAnHour)
	w.Open(other, fixture.InAnHour)

	w.Close(fixture.Fingerprint)

	listed := w.List()
	// Require the other key's window alone
	if len(listed) != 1 || listed[0].Window != other {
		t.Errorf("windows = %v, want %v alone", listed, other)
	}
}
