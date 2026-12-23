package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// init asks the home's isolation first, every choice with its needs and their states on rows of their own and the VM
// recommended, then the home's name, the offered one taken with Enter, then whether it starts at boot, then the review,
// and Esc steps back through each.
func TestFlowInitAsksWhereTheHomeRunsThenTheName(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys("init", enter)...)

	// Require the isolations, each with its needs, and what the VM is below them
	requireLines(t, m, "Which isolation does the home run in?", "❯ VM   recommended", "    /dev/kvm          KVM open to you                ✓ installed", "    Service manager   your service manager answers   ✓ installed", "  Process", "    Docker Engine     29.9.3                         ✓ installed", "", "  The cage runs on a kernel of its own, inside the home's VM.")

	m, _ = drive(m, enter)

	// Require the name, offered as the home's
	requireLines(t, m, "What is the home called?", "The home goes by this name, which starts as this folder's name.", "❯ o3s")

	m, _ = drive(m, append(append([]tea.Msg{clearAll}, typed(fixture.HomeName)...), enter)...)

	// Require the start at boot, left to the user's own start
	requireLines(t, m, "Start this home at boot?", "The machine starts the home's cage once it boots, before anyone logs in.", "  1. Yes", "❯ 2. No")

	m, _ = drive(m, enter)

	// Require the review, naming the home inside its VM with its isolation, its name and its start at boot on rows of their own
	requireLines(t, m, "Create the o3s home "+fixture.HomeName+"?", "The home runs its cage inside its own VM.", "  Isolation       VM", "  Name            "+fixture.HomeName, "  Start at boot   No", "", "❯ Create          makes the home", "↑/↓ move · c create · esc back")

	m, _ = drive(m, esc, esc, esc, esc)

	// Require the menu again
	requireLines(t, m, "What do you want to do?")
}

// Where the review's isolation changes, init asks the isolation again from the one taken and returns to the review with the
// name and the start at boot as they were.
func TestFlowInitReturnsToTheReviewFromAChangedPlace(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys("init", enter, enter, enter, enter)...)

	m, _ = drive(m, up, up, up, enter, down, enter)

	// Require the review with the process, the name and the start at boot as they were
	requireLines(t, m, "Create the o3s home o3s?", "The home runs its cage on this machine's kernel.", "❯ Isolation       Process", "  Name            o3s", "  Start at boot   No")
}

// init's trail stops at init on every screen, the review, the steps and the done screen included, and the home's name
// reads the same from the review to the done screen.
func TestFlowInitKeepsItsTrailAtInit(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys("init", enter, enter)...)
	m, _ = drive(m, append(append([]tea.Msg{clearAll}, typed(fixture.HomeName)...), enter, enter)...)

	// Require the review on init's trail, naming the home
	requireLines(t, m, "home / init", "Create the o3s home "+fixture.HomeName+"?")

	m, _ = drive(m, keys("c")...)

	// Require the done screen on init's trail, naming the same home
	requireLines(t, m, "home / init", "Created the o3s home "+fixture.HomeName)
}
