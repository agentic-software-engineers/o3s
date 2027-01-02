package tui

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A host line the firewall fails to read stays on the screen with the rule it breaks, and the fixed line goes on.
func TestFlowFirewallHoldsAnUnreadableHost(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(inGroup(t, m, "firewall"), keys(enter, fixture.NewHost+" bad_name", enter)...)

	// Require the line held with its rule
	requireLines(t, m, "❯ "+fixture.NewHost+" bad_name", `✗ invalid · "bad_name" is not a host name`)

	m, _ = drive(m, keys(clearAll, fixture.NewHost, enter)...)

	// Require the ports next
	requireLines(t, m, "Which ports?")
}

// The host the user types joins the trail, so the questions after it name the host they are about.
func TestFlowFirewallNamesTheTypedHostInTheTrail(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(inGroup(t, m, "firewall"), keys(enter, fixture.NewHost, enter)...)

	// Require the host in the trail above the ports
	requireLines(t, m, "home / firewall / Allowed / Allow a host / "+fixture.NewHost, "", "Which ports?")
}
