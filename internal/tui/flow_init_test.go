package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// init asks the home's name, the offered one taken with Enter, then where the home runs, the VM recommended and its
// needs unfolded, then the confirmation, and Esc steps back through each.
func TestFlowInitAsksTheNameThenWhereTheHomeRuns(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys("init", enter)...)

	// Require the name, offered as the home's
	requireLines(t, m, "Name", "The name the home goes by. It starts as this folder's name.", "❯ o3s")

	m, _ = drive(m, append(append([]tea.Msg{clearAll}, typed(fixture.HomeName)...), enter)...)

	// Require the places, the VM recommended with its need unfolded and what it is below
	requireLines(t, m, "Where does the home run?", "❯ VM home   recommended", "    ● /dev/kvm", "  Process home", "", "  The VM home runs the cage on a kernel of its own.")

	m, _ = drive(m, enter)

	// Require the confirmation, naming the home inside its VM
	requireLines(t, m, "Creates the o3s home "+fixture.HomeName+", inside its own VM", "Apply?")

	m, _ = drive(m, esc, esc, esc)

	// Require the menu again
	requireLines(t, m, "What do you want to do?")
}
