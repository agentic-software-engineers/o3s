package tui

import "testing"

// Enter and Esc after a command both go back to the cage's view on the action it ran.
func TestFlowCageGoesBackAfterACommand(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(chosen(t, m, "cage"), keys(down, down, enter, "s")...)

	// Require the stop's output and the ways back
	requireLines(t, m, "$ o3s cage stop", "ran cage stop", "✓ done")

	entered, _ := drive(m, enter)
	escaped, _ := drive(m, esc)

	// Require the cage's view on the action it ran on both keys
	requireLines(t, entered, "home / cage", "❯ Stop")
	requireLines(t, escaped, "home / cage", "❯ Stop")
}
