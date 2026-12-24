package tui

import (
	"slices"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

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

// lingerStep is the administrator's step that keeps the test's user's manager running from boot.
const lingerStep = "sudo loginctl enable-linger " + fixture.HostUser

// Where the user's manager runs from login, the start at boot ends waiting on it and offers the administrator's step
// next, which Enter runs on the real terminal. The command's own warning stays off the screen.
func TestFlowCageOffersTheAdministratorsStepAfterTheStartAtBoot(t *testing.T) {
	h := homeNamed(t, "running")
	h.LingerStep = lingerStep
	m, ran := onHome(t, h, usualWidth, usualHeight)
	m, _ = drive(m, keys("cage", enter, down, down, down, enter, "e")...)

	// Require the trail at the action, the start waiting and the step next, Enter opening it
	requireLines(t, m, "home / cage / Start at boot", "  Start at boot   ! waiting  the user's manager runs from login", "", "❯ Next: "+lingerStep+"  lets the home start before anyone logs in", "enter open · esc back")
	lacksLine(t, m, "ran autostart")

	m, _ = drive(m, enter)

	// Require the start at boot run again, this time on the real terminal
	if want := [][]string{{"autostart", "enable"}, {"autostart", "enable"}}; !slices.EqualFunc(want, *ran, slices.Equal) {
		t.Errorf("ran %v, want %v", *ran, want)
	}
}

// Where the user's manager runs from boot already, the start at boot ends done with nothing next.
func TestFlowCageEndsTheStartAtBootDoneWhereTheManagerRunsFromBoot(t *testing.T) {
	h := homeNamed(t, "running")
	h.LingerStep = ""
	m, _ := onHome(t, h, usualWidth, usualHeight)

	m, _ = drive(m, keys("cage", enter, down, down, down, enter, "e")...)

	// Require the start done, and Esc alone in the hints
	requireLines(t, m, "  Start at boot   ✓ done", "esc back")
}
