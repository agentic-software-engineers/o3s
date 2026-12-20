package menutest

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

// docsMenu is the file that draws the menu for the docs site, one map of screens per home.
var docsMenu = filepath.Join("..", "..", "..", "docs", "menu.json")

// The docs draw every screen of the menu on every home, so the site's map of screens follows the menu as it is. Run
// the tests with -update to write the file afresh.
func TestTheDocsDrawTheMenu(t *testing.T) {
	states := map[string]map[string]Node{}
	// Draw the screens of every home
	for _, h := range Homes() {
		nodes, err := Map(h.Home)
		// Report a menu the walk fails to follow
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		states[h.Name] = nodes
	}
	b, _ := json.MarshalIndent(map[string]any{"states": states}, "", "  ")
	want := string(b) + "\n"

	// Write the file afresh where the run asks for it
	if f := flag.Lookup("update"); f != nil && f.Value.String() == "true" {
		// Stop where the file fails to write
		if err := os.WriteFile(docsMenu, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(docsMenu)

	// Require the file to draw the menu as it is
	if err != nil || string(got) != want {
		t.Errorf("%s differs from the menu, run go test ./internal/menu/menutest -run %s -update: %v", docsMenu, t.Name(), err)
	}
}

// Every screen names the part it plays, so the map reads the same in every home.
func TestEveryScreenNamesItsRole(t *testing.T) {
	// Look at the screens of every home
	for _, h := range Homes() {
		nodes, err := Map(h.Home)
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
		nodes, err := Map(h.Home)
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
		nodes, err := Map(h.Home)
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
