package tui

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A secret's name that fails to read as an uppercase env name stays on the screen with the rule it breaks.
func TestFlowSecretHoldsALowercaseName(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(inGroup(t, m, "credential"), keys(enter, "lower", enter)...)

	// Require the name held with its rule
	requireLines(t, m, "❯ lower", `✗ invalid · "lower" is not an uppercase env name`)
}

// The name of a new secret joins the trail, so its value names the secret it is for.
func TestFlowSecretNamesTheNewSecretInTheTrail(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(inGroup(t, m, "credential"), keys(enter, fixture.NewSecret, enter)...)

	// Require the name in the trail above the value
	requireLines(t, m, "home / credential / Secrets / Add a secret / "+fixture.NewSecret, "", "What is the secret's value?")
}

// The host a new secret binds to joins the trail after its name, so the questions after it name both.
func TestFlowSecretNamesTheBoundHostInTheTrail(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(inGroup(t, m, "credential"), keys(enter, fixture.NewSecret, enter, enter, enter)...)

	m, _ = drive(m, enter)

	// Require the secret and its host in the trail, which the header cuts at its start where it runs long
	if want := "home / credential / Secrets / Add a secret / " + fixture.NewSecret + " / " + fixture.Host; stripped(m.trail()) != want {
		t.Errorf("trail = %q, want %q", stripped(m.trail()), want)
	}
}
