package tui

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// An update that leaves the cli out confirms the parts left marked and keeps the menu running.
func TestFlowUpdateWithoutTheCli(t *testing.T) {
	m, ran := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(m, keys("upd", enter, space, enter)...)

	// Require the cli left out of the confirmation
	requireLines(t, m, "~ stack   1 file, 2 images", "Updates 2 parts")
	lacksLine(t, m, "~ "+menu.CLI)

	m, quit := drive(m, typed("y")...)

	// Require the update done
	requireLines(t, m, "✓ done")
	// Report a menu that left or ran anything but the update
	if quit || len(*ran) != 1 {
		t.Errorf("quit %v, ran %v, want one update and the menu open", quit, *ran)
	}
}

// An update with every part unmarked goes back to the update's view and runs nothing, as the user chose no part.
func TestFlowUpdateWithNothingMarkedGoesBackToItsView(t *testing.T) {
	m, ran := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(m, keys("upd", enter)...)

	m = inTab(t, m, nil)

	// Require the update's view again, without the words of a check
	lacksLine(t, m, "Everything is up to date.")
	// Report a menu that left the view or ran anything
	if m.state != asking || m.q.Role != "Update" || len(*ran) != 0 {
		t.Errorf("state %v at %q, ran %v, want the update's view and nothing run", m.state, m.q.Role, *ran)
	}
}
