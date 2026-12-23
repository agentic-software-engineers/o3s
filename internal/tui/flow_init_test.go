package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// init asks where the home runs first, every place with its needs on rows of their own and the VM recommended, then
// the home's name, the offered one taken with Enter, then whether it starts at boot, then the confirmation, and Esc
// steps back through each.
func TestFlowInitAsksWhereTheHomeRunsThenTheName(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys("init", enter)...)

	// Require the places, each with its needs, and what the VM home is below them
	requireLines(t, m, "Where does the home run?", "❯ VM home   recommended", "    ✓ /dev/kvm          KVM open to you", "    ✓ Service manager   your service manager answers", "  Process home", "    ✓ Docker Engine     29.9.3", "", "  The VM home runs the cage on a kernel of its own.")

	m, _ = drive(m, enter)

	// Require the name, offered as the home's
	requireLines(t, m, "Name", "The name the home goes by. It starts as this folder's name.", "❯ o3s")

	m, _ = drive(m, append(append([]tea.Msg{clearAll}, typed(fixture.HomeName)...), enter)...)

	// Require the start at boot, left to the user's own start
	requireLines(t, m, "Start this home at boot?", "The machine starts the home's cage once it boots, before anyone logs in.", "  1. Yes", "❯ 2. No")

	m, _ = drive(m, enter)

	// Require the confirmation, naming the home inside its VM
	requireLines(t, m, "Apply?", "Creates the o3s home "+fixture.HomeName+", inside its own VM")

	m, _ = drive(m, esc, esc, esc, esc)

	// Require the menu again
	requireLines(t, m, "What do you want to do?")
}
