package menutest

import (
	"testing"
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
