package tui

import "testing"

// The main menu fits the smallest screen, so it passes letters by and names no search.
func TestFlowMainMenuOffersNoSearch(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(m, typed("fi")...)

	// Require every group in view, the hints free of search
	requireLines(t, m, "❯ approval", "  update")
	lacksLine(t, m, "search")
}

// The main menu names the groups alone and describes the group under the cursor directly below it, the description
// following the cursor as it moves.
func TestFlowMainMenuDescribesTheHighlightedGroup(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(m, down)

	// Require the description under the group the cursor moved to, and the one it left bare
	requireLines(t, m, "  approval", "❯ cage", "    VM, stack and cage", "  feature")
	lacksLine(t, m, "what waits for your answer")
}
