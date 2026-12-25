package tui

import (
	"context"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// A machine that keeps several homes asks which one first, and the menu works on the home picked from then on.
func TestFlowPicksAHomeAmongSeveral(t *testing.T) {
	several := homeNamed(t, "outside")
	several.Homes, several.Pick = []string{fixture.OtherHomeName, homes.Default}, true
	picked := homeNamed(t, "running")
	picked.Name = fixture.OtherHomeName
	var to string
	m := newModel(t.Context(), Config{
		Home: func(context.Context) menu.Home {
			// Read the picked home once the user picks one
			if to != "" {
				return picked
			}
			return several
		},
		Pick: func(home string) { to = home },
	})
	m.width, m.height = usualWidth, usualHeight
	m, _ = settle(m, m.Init())

	// Require the homes offered
	requireLines(t, m, "Which home?", "This machine keeps several homes.", "❯ "+fixture.OtherHomeName)

	m, _ = drive(m, enter)

	// Require the pick handed on and the picked home's menu
	if to != fixture.OtherHomeName {
		t.Errorf("picked %q, want %q", to, fixture.OtherHomeName)
	}
	requireLines(t, m, "What do you want to do?")
}
