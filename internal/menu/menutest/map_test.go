package menutest

import (
	"errors"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// Every screen names the part it plays, so the map reads the same in every home.
func TestEveryScreenNamesItsRole(t *testing.T) {
	// Look at the screens of every home
	for _, h := range Homes() {
		nodes, err := Map(h.Home, nil)
		// Report a menu the walk fails to follow
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		// Require a title on every screen
		for id, n := range nodes {
			// Name a screen without a role
			if n.Title == "" {
				t.Errorf("%s: screen %s lacks a role", h.Name, id)
			}
		}
	}
}

// A screen that shows in several homes keeps its name and its kind in each, so the site places it once.
func TestAScreenKeepsItsNameAcrossHomes(t *testing.T) {
	kinds := map[string]string{}
	// Compare the screens of every home
	for _, h := range Homes() {
		nodes, err := Map(h.Home, nil)
		// Report a menu the walk fails to follow
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		// Require one kind and role per name
		for id, n := range nodes {
			k := n.Kind + " " + n.Title
			// Name a screen that changes between homes
			if seen, ok := kinds[id]; ok && seen != k {
				t.Errorf("%s: screen %s is %s here and %s elsewhere", h.Name, id, k, seen)
			}
			kinds[id] = k
		}
	}
}

// Every way on from a screen leads to a screen of the same home.
func TestEveryEdgeLeadsToAScreen(t *testing.T) {
	// Follow the edges of every home
	for _, h := range Homes() {
		nodes, err := Map(h.Home, nil)
		// Report a menu the walk fails to follow
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		// Require every edge to land on a screen
		for id, n := range nodes {
			// Follow every edge of the screen
			for _, e := range n.Options {
				// Name an edge that lands nowhere
				if _, ok := nodes[e.Next]; !ok {
					t.Errorf("%s: %s leads by %q to %s, which the map lacks", h.Name, id, e.Label, e.Next)
				}
			}
		}
	}
}

// Every screen of the map opens from its path on its home: a screen at itself, and a done screen and one past typing
// at a question before them, which leaves the home as it is.
func TestEveryScreenOpensFromItsPath(t *testing.T) {
	// Open every home at each of its screens
	for _, h := range Homes() {
		nodes, err := Map(h.Home, nil)
		// Report a menu the walk fails to follow
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		// Open at every screen the map draws
		for id, n := range nodes {
			a, err := menu.Replay(h.Home, n.Path)
			// Report a path the menu fails to follow
			if err != nil {
				t.Errorf("%s: open at %s: %v", h.Name, id, err)
				continue
			}
			q, done := menu.Next(h.Home, a)
			got := ShownAt(h.Home, a)
			// Require the screen itself, or a question before it that asks on
			switch {
			case done:
				t.Errorf("%s: the path of %s ends its dialog", h.Name, id)
			case n.Opens == "" && got != id:
				t.Errorf("%s: open at %s shows %s", h.Name, id, got)
			case n.Opens == menu.Typing && !typing(q):
				t.Errorf("%s: open at %s shows %s, want a question that takes typing", h.Name, id, got)
			}
		}
	}
}

// A path that picks a row the home lacks names the row.
func TestAPathNamesTheRowTheHomeLacks(t *testing.T) {
	path := menu.Answers{{Key: "do", Values: []string{"credential"}}, {Key: "view", Values: []string{"Secrets", "<secret>"}}}
	h := full()
	h.Secrets = nil

	_, err := menu.Replay(h, path)

	// Require the row named
	if !errors.Is(err, menu.ErrNoRow) || !strings.Contains(err.Error(), "<secret>") {
		t.Errorf("Replay(a secret's detail without secrets) = %v, want %v naming <secret>", err, menu.ErrNoRow)
	}
}

// A path through a view's tab takes the first row of that tab, so a binding's row leads to the host that binds it.
func TestAPathTakesTheRowOfItsTab(t *testing.T) {
	path := menu.Answers{{Key: "do", Values: []string{"firewall"}}, {Key: "view", Values: []string{"Secrets", "<host>"}}}

	a, err := menu.Replay(full(), path)

	// Require the host that binds the secret
	if err != nil || len(a) != 2 || a[1].Values[1] != fixture.Subdomain {
		t.Errorf("Replay(a binding's row) = %v, %v, want the row of %s", a, err, fixture.Subdomain)
	}
}

// The index leads with the most direct way to a screen: of two ways that pick the same rows, the one of fewer answers
// goes first, so a screen the home view opens itself opens there and not through another group's key.
func TestTheIndexLeadsWithTheMostDirectWay(t *testing.T) {
	direct := menu.Answers{{Key: "do", Values: []string{"Secrets", "<held-secret>"}}}
	detour := menu.Answers{{Key: "do", Values: []string{"Secrets", "+keys"}}, {Key: "view", Values: []string{"Secrets", "<held-secret>"}}}
	screen := "credential/Secrets/<held-secret>"
	states := map[string]map[string]Node{
		"detour": {screen: {Path: detour}},
		"direct": {screen: {Path: direct}},
	}

	got := Index(states)[screen]

	// Require the way of fewer answers first
	if len(got) != 2 || len(got[0].Path) != len(direct) {
		t.Errorf("Index() = %v, want %v first", got, direct)
	}
}

// A screen the walk reaches by several ways opens by its most direct one: a row the home view's tab shows opens from
// that tab, not through another group's key and its tab.
func TestAScreenOpensByItsMostDirectWay(t *testing.T) {
	nodes, err := Map(full(), nil)

	// Require every screen a home view's tab shows to open from that tab in one answer
	for _, screen := range []string{"credential/Secrets/<held-secret>", "feature/Installed/<feature>"} {
		// Require the one answer of the home view
		if n, ok := nodes[screen]; err != nil || !ok || len(n.Path) != 1 {
			t.Errorf("Map() = %v, %s opens by %v, want one answer of the home view", err, screen, n.Path)
		}
	}
}
