package tui

import (
	"slices"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/menu/menutest"
)

// A menu that opens at the answers of a walk shows the trail the walk shows, each answer by how its question shows it.
func TestAMenuOpenedAtAWalkShowsItsTrail(t *testing.T) {
	homes := menutest.Homes()
	h := homes[slices.IndexFunc(homes, func(h menutest.Home) bool { return h.Name == "running" })].Home
	walked, _ := onHome(t, h, usualWidth, usualHeight)
	walked, _ = drive(toTab(t, walked, walked.field.(view), "Hosts"), down, enter, enter)

	opened := appOn(t, Config{Home: walked.cfg.Home, Start: walked.answers})
	opened.width, opened.height = usualWidth, usualHeight
	opened, _ = settle(opened, opened.Init())

	// Require the trail of the walk
	if got, want := stripped(opened.trail()), stripped(walked.trail()); got != want {
		t.Errorf("trail opened at %v = %q, want %q", walked.answers, got, want)
	}
}
