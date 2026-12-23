package tui

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// A project's removal starts off its action, so Enter alone deletes nothing.
func TestFlowProjectRemovalStartsOffItsAction(t *testing.T) {
	m, ran := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(m, keys("proj", enter, down, down, enter, enter, enter)...)

	// Require the review still asking
	if m.q.Kind != menu.Review {
		t.Errorf("screen = %q, want the review", m.q.Key)
	}
	// Report a removal run on Enter alone
	if len(*ran) != 0 {
		t.Errorf("ran %v, want nothing", *ran)
	}
}
