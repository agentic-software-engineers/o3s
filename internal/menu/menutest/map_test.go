package menutest

import (
	"errors"
	"testing"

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

// Every screen of the map that picks alone reach opens at its name, and the menu opens there on the screen the name
// gives.
func TestTheMenuOpensAtAScreenByItsName(t *testing.T) {
	// Open every home at each of its screens
	for _, h := range Homes() {
		nodes, err := Map(h.Home, nil)
		// Report a menu the walk fails to follow
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		reached := map[string]bool{}
		// Open at every screen the map draws
		for id := range nodes {
			a, err := menu.At(h.Home, id)
			// Leave a screen past a question the user answers to the screens out of reach
			if errors.Is(err, menu.ErrNoScreen) {
				continue
			}
			// Report a name the menu fails to resolve
			if err != nil {
				t.Fatalf("%s: open at %s: %v", h.Name, id, err)
			}
			// Require the screen the name gives
			if got := shownAt(h.Home, a); got != id {
				t.Errorf("%s: open at %s shows %s", h.Name, id, got)
			}
			reached[id] = true
		}
		// Require every group and the first screen of every adding dialog the home offers
		for _, id := range reachable[h.Name] {
			// Name a screen that stays out of reach
			if !reached[id] {
				t.Errorf("%s: the menu fails to open at %s", h.Name, id)
			}
		}
	}
}

// reachable are screens every home opens at, the groups and the first screen of the adding dialogs it offers.
var reachable = map[string][]string{
	"running": {
		menu.MainScreen, "cage", "feature", "firewall", "project", "secret", "update",
		"firewall/Allowed/+add/hosts", "secret/Secrets/+add/name", "project/Projects/+add/repos",
		"feature/Stores/+add/store", "firewall/Allowed/<host>", "update/Update/cli,stack/apply",
	},
	"outside": {menu.MainScreen},
}

// A screen past a question the user answers stays out of reach, as the menu holds no answer to give it.
func TestTheMenuLeavesAScreenPastTypingOutOfReach(t *testing.T) {
	h := full()
	_, err := menu.At(h, "firewall/Allowed/+add/apply")
	// Require the screen out of reach
	if !errors.Is(err, menu.ErrNoScreen) {
		t.Fatalf("open past the hosts typed: got %v, want %v", err, menu.ErrNoScreen)
	}
}

// shownAt names the screen the menu shows after the answers, as the map names it.
func shownAt(h menu.Home, a menu.Answers) string {
	asked := make([]menu.Question, len(a))
	// Ask every question the answers give
	for i := range a {
		asked[i], _ = menu.Next(h, a[:i])
	}
	q, _ := menu.Next(h, a)
	return placeholders(h).Screen(a, asked, q)
}
