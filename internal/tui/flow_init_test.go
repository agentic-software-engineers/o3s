package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// renaming are the keys that edit the review's name to the fixture's home, from the action up to the name's row.
var renaming = append(append([]tea.Msg{up, up, enter, clearAll}, typed(fixture.HomeName)...), enter)

// init asks the home's isolation first, every choice with its needs and their states on rows of their own and the VM
// recommended, then goes straight to the review with the folder's name and the user's own start as its defaults, and
// Esc steps back through each.
func TestFlowInitGoesFromTheIsolationStraightToTheReview(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys("init", enter)...)

	// Require the isolations, each with its needs, and what the VM is below them
	requireLines(t, m, "Which isolation does the home run in?", "❯ VM   recommended", "    /dev/kvm          KVM open to you                ✓ ready", "    Service manager   your service manager answers   ✓ ready", "  Process", "    Docker Engine     29.9.3                         ✓ installed", "", "  The cage runs on a kernel of its own, inside the home's VM.")

	m, _ = drive(m, enter)

	// Require the review, naming the home inside its VM with its isolation, its name and its start at boot on rows of their own
	requireLines(t, m, "Create the o3s home o3s?", "The home runs its cage inside its own VM.", "  Isolation       VM", "  Name            o3s", "  Start at boot   No", "", "❯ Create          makes the home", "↑/↓ move · c create · esc back")

	m, _ = drive(m, esc, esc)

	// Require the menu again
	requireLines(t, m, "What do you want to do?")
}

// The review's name asks for the home's name from the one it holds, and returns to the review on that row with the
// name given.
func TestFlowInitEditsTheNameFromTheReview(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys("init", enter, enter)...)

	m, _ = drive(m, up, up, enter)

	// Require the name, offered as the folder's
	requireLines(t, m, "What is the home called?", "The home goes by this name, which starts as this folder's name.", "❯ o3s")

	m, _ = drive(m, append([]tea.Msg{clearAll}, append(typed(fixture.HomeName), enter)...)...)

	// Require the review on the name's row with the name given
	requireLines(t, m, "Create the o3s home "+fixture.HomeName+"?", "❯ Name            "+fixture.HomeName, "  Start at boot   No")
}

// The review's start at boot asks whether the home starts at boot, left at the user's own start, and returns to the
// review with the answer given.
func TestFlowInitEditsTheStartAtBootFromTheReview(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys("init", enter, enter)...)

	m, _ = drive(m, up, enter)

	// Require the start at boot, left to the user's own start
	requireLines(t, m, "Start this home at boot?", "The machine starts the home's cage once it boots, before anyone logs in.", "  1. Yes", "❯ 2. No")

	m, _ = drive(m, up, enter)

	// Require the review with the start at boot
	requireLines(t, m, "Create the o3s home o3s?", "❯ Start at boot   Yes")
}

// Where the review's isolation changes, init asks the isolation again from the one taken and returns to the review
// with the name and the start at boot as the user edited them.
func TestFlowInitReturnsToTheReviewFromAChangedPlace(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys("init", enter, enter)...)
	m, _ = drive(m, renaming...)
	m, _ = drive(m, down, enter, up, enter)

	m, _ = drive(m, up, up, enter, down, enter)

	// Require the review with the process, the name and the start at boot as they were
	requireLines(t, m, "Create the o3s home "+fixture.HomeName+"?", "The home runs its cage on this machine's kernel.", "❯ Isolation       Process", "  Name            "+fixture.HomeName, "  Start at boot   Yes")
}

// init's trail stops at init on every screen, the review, the steps and the done screen included, and the home's name
// reads the same from the review to the done screen.
func TestFlowInitKeepsItsTrailAtInit(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys("init", enter, enter)...)
	m, _ = drive(m, renaming...)

	// Require the review on init's trail, naming the home
	requireLines(t, m, "home / init", "Create the o3s home "+fixture.HomeName+"?")

	m, _ = drive(m, keys("c")...)

	// Require the done screen on init's trail, naming the same home
	requireLines(t, m, "home / init", "Created the o3s home "+fixture.HomeName)
}
