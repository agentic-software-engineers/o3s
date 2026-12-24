package tui

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A destination that fails to read as a single host stays on the screen with the rule it breaks.
func TestFlowKeyHoldsAWildcardDestination(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(chosen(t, m, "key"), keys(enter, fixture.Key, enter, fixture.OtherWildcard, enter)...)

	// Require the destination held with its rule
	requireLines(t, m, "❯ "+fixture.OtherWildcard, `✗ invalid · "`+fixture.OtherWildcard+`" is not a host name`)
}
