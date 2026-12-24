package tui

import "testing"

// The main menu fits the smallest screen, so it passes letters by and names no search.
func TestFlowMainMenuOffersNoSearch(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(m, typed("fi")...)

	// Require every group in view, the hints free of search
	requireLines(t, m, "❯ approval     what waits for your answer · 2 pending", "  update       the cli, the stack and the features")
	lacksLine(t, m, "search")
}
