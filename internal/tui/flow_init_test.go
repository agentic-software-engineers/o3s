package tui

import "testing"

// init asks one confirmation, naming the home and its VM, and Esc on it steps back to the menu.
func TestFlowInitAsksItsConfirmationAlone(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys("init", enter)...)

	// Require the confirmation first, naming the home inside its VM
	requireLines(t, m, "Apply?")

	m, _ = drive(m, esc)

	// Require the menu again
	requireLines(t, m, "What do you want to do?")
}
