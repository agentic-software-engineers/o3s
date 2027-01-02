package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// The start screen names itself home in the trail beside the wordmark.
func TestTheStartScreenNamesHomeInTheTrail(t *testing.T) {
	m, _ := onHome(t, menu.Home{Dir: fixture.HomeDir, Exists: true}, usualWidth, usualHeight)

	got := screen(m)

	// Require home beside the wordmark's foot
	if got[len(wordmark)-1] != "home" {
		t.Errorf("trail = %q, want home", got[len(wordmark)-1])
	}
}

// A step adds its answer to the trail after home.
func TestAStepAddsItsAnswerAfterHome(t *testing.T) {
	m, _ := onHome(t, menu.Home{Dir: fixture.HomeDir, Exists: true}, usualWidth, usualHeight)

	m = inGroup(t, m, "credential")

	// Require the answer after home
	if got := screen(m)[len(wordmark)-1]; got != "home / credential" {
		t.Errorf("trail = %q, want home / credential", got)
	}
}

// The small header names the start screen home on its second line.
func TestTheSmallHeaderNamesHomeInTheTrail(t *testing.T) {
	m, _ := onHome(t, menu.Home{Dir: fixture.HomeDir, Exists: true}, mastheadMinWidth-1, mastheadMinHeight)

	got := strings.Split(stripped(m.View().Content), "\n")

	// Require home on the header's second line
	if got[1] != "home" {
		t.Errorf("trail = %q, want home", got[1])
	}
}

// A menu that opens at a group's view starts its trail with home, as a walk there does.
func TestAMenuOpenedAtAGroupStartsItsTrailWithHome(t *testing.T) {
	m := appOn(t, Config{Home: func(context.Context) menu.Home { return menu.Home{Dir: fixture.HomeDir, Exists: true} }, Start: menu.Open("secret")})
	m.width, m.height = usualWidth, usualHeight

	m, _ = settle(m, m.Init())

	// Require home before the group and the tab the menu opened at
	if got := stripped(m.trail()); got != "home / credential / Secrets" {
		t.Errorf("trail = %q, want home / credential / Secrets", got)
	}
}
