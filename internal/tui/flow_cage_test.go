package tui

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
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

// Where the system leaves lingering to an administrator, the step it names stays on the screen after the start at boot.
func TestFlowCageNamesTheAdministratorsStepOfTheStartAtBoot(t *testing.T) {
	h := homeNamed(t, "running")
	h.Boots = true
	step := "warning: run sudo loginctl enable-linger " + fixture.HostUser
	m := newModel(Config{
		Home:       func() menu.Home { return h },
		Background: DarkBackground,
		Runner:     recorded{"autostart enable": fixture.Message + "\n" + step + "\n"},
	})
	m.width, m.height = usualWidth, usualHeight
	m, _ = settle(m, m.Init())

	m, _ = drive(m, keys("cage", enter, down, down, down, enter, "e")...)

	// Require the trail at the action, then the step beside the success
	requireLines(t, m, "home / cage / Start at boot", "$ o3s autostart enable", fixture.Message, step, "✓ done")
}
