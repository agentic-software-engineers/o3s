package tui

import (
	"slices"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// Enter and Esc after a command both go back to the cage's view on the action it ran.
func TestFlowCageGoesBackAfterACommand(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(inGroup(t, m, "cage"), keys(down, down, enter, "s")...)

	// Require the stop's output and the ways back
	requireLines(t, m, "$ o3s cage stop", "ran cage stop", "✓ done")

	entered, _ := drive(m, enter)
	escaped, _ := drive(m, esc)

	// Require the cage's view on the action it ran on both keys
	requireLines(t, entered, "home / cage", "❯ Stop")
	requireLines(t, escaped, "home / cage", "❯ Stop")
}

// The start at boot runs in steps from the cage view and ends on them, the command's own output off the screen.
func TestFlowCageEndsTheStartAtBootOnItsSteps(t *testing.T) {
	m, ran := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(inGroup(t, m, "cage"), keys(down, down, down, down, enter, "e")...)

	// Require the trail at the action, the start done and Esc alone, the output left out
	requireLines(t, m, "home / cage / Cage / Start at boot", "  Start at boot   ✓ done", "esc back")
	lacksLine(t, m, "ran autostart")
	// Require the start at boot asked for its steps
	if want := [][]string{{"autostart", "enable", menu.StepsFlag}}; !slices.EqualFunc(want, *ran, slices.Equal) {
		t.Errorf("ran %v, want %v", *ran, want)
	}
}
