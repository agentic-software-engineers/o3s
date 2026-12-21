package menutest

import (
	"errors"
	"strings"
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

// Every screen of the map opens from its path on its home: a screen at itself, and a done screen at the dialog's last
// question, which the path's last answer fills in.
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
			_, done := menu.Next(h.Home, a)
			// Require a done screen's path to finish its dialog, and one before its last answer to ask on
			if n.Opens == menu.Runs {
				_, doneBefore := menu.Next(h.Home, a[:len(a)-1])
				// Name a done screen whose path ends elsewhere
				if !done || doneBefore {
					t.Errorf("%s: the path of %s finishes %v, and %v before its last answer", h.Name, id, done, doneBefore)
				}
				continue
			}
			// Require the screen the path leads to
			if got := shownAt(h.Home, a); done || got != id {
				t.Errorf("%s: open at %s shows %s, done %v", h.Name, id, got, done)
			}
		}
	}
}

// A path that picks a row the home lacks names the row.
func TestAPathNamesTheRowTheHomeLacks(t *testing.T) {
	path := menu.Answers{{Key: "do", Values: []string{"secret"}}, {Key: "view", Values: []string{"Secrets", "<secret>"}}}
	h := full()
	h.Secrets = nil

	_, err := menu.Replay(h, path)

	// Require the row named
	if !errors.Is(err, menu.ErrNoRow) || !strings.Contains(err.Error(), "<secret>") {
		t.Errorf("Replay(a secret's detail without secrets) = %v, want %v naming <secret>", err, menu.ErrNoRow)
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
