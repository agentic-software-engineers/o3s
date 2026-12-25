package tui

import "testing"

// A secret's name that fails to read as an uppercase env name stays on the screen with the rule it breaks.
func TestFlowSecretHoldsALowercaseName(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(chosen(t, m, "credential"), keys(enter, "lower", enter)...)

	// Require the name held with its rule
	requireLines(t, m, "❯ lower", `✗ invalid · "lower" is not an uppercase env name`)
}
