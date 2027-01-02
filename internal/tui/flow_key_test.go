package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A destination that fails to read as a single host stays on the screen with the rule it breaks.
func TestFlowKeyHoldsAWildcardDestination(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(inGroup(t, m, "credential"), keys(right, enter, fixture.Key, enter, fixture.OtherWildcard, enter)...)

	// Require the destination held with its rule
	requireLines(t, m, "❯ "+fixture.OtherWildcard, `✗ invalid · "`+fixture.OtherWildcard+`" is not a host name`)
}

// The keys' table keeps every key's kind and agent whole on the smallest screen, and its destinations on a screen of
// eighty columns.
func TestFlowKeyTableFitsItsColumns(t *testing.T) {
	// Check the table at both widths
	for width, header := range map[int]string{60: "AGENT", 80: "DESTINATIONS"} {
		m, _ := onHome(t, homeNamed(t, "running"), width, usualHeight)

		m, _ = drive(inGroup(t, m, "credential"), right)

		// Require the column's label whole on the heading
		if !slices.ContainsFunc(screen(m), func(l string) bool { return strings.Contains(l, " "+header+" ") || strings.HasSuffix(l, " "+header) }) {
			t.Errorf("at %d columns the heading lacks %s whole:\n%s", width, header, strings.Join(screen(m), "\n"))
		}
	}
}
