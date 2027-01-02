package tui

import (
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// The home opens at its Home tab: the tabs on the title line, the stack's facts, then what waits for the user, the
// cage and the update, and what the cage can do below them.
func TestFlowTheHomeOpensAtItsHomeTab(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	// Require the tabs, the facts above the rows and the rows in their order
	requireLines(t, m, homeTitle, "The home at a glance, what waits for you, and what the cage can do.", "", "  Cage     ● running", "  Host     ● running", "  Starts   by hand", "", "❯ 2 wait for your answer   on Activity", "  The cage                 open, start, stop", "  Update                   cli "+fixture.Version+" -> "+fixture.NewerVersion, "REACHES")
}

// Esc from a dialog a home tab led into lands back on that tab, on the row it began at.
func TestFlowEscFromAHomeTabsDialogLandsOnItsRow(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(toTab(t, m, m.field.(view), "Hosts"), down, enter)

	m, _ = drive(m, esc)

	v, isView := m.field.(view)
	tab, l := v.current()
	o, _ := l.highlighted()
	// Require the Hosts tab with the host it began at under the cursor
	if !isView || tab.Name != "Hosts" || !strings.HasSuffix(o.Value, fixture.Host) {
		t.Errorf("after Esc: tab %q on %q, want Hosts on %s:\n%s", tab.Name, o.Value, fixture.Host, strings.Join(screen(m), "\n"))
	}
}

// The home marks every warning of what the cage can do with the symbol of its state: rights beyond the features' need,
// rights it cannot read, a feature with full privileges and what an editor forwards.
func TestFlowTheHomeMarksEveryWarning(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, 60)

	shown := strings.Join(screen(m), "\n")
	// Require every warning with its mark
	for _, w := range []status.Word{status.More, status.RightsUnknown, status.Privileged, status.Forwarded} {
		// Require the warning's symbol before its word
		if mark := stripped(stateView(w)); !strings.Contains(shown, mark) {
			t.Errorf("screen lacks %q:\n%s", mark, shown)
		}
	}
}
