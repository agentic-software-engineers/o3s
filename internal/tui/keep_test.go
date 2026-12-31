package tui

import (
	"slices"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// A view asked again keeps the tab the user is on and the marks the user set, and a row that came in since takes the
// mark its question gives it.
func TestAViewAskedAgainKeepsThePlaceAndMarksTheNewRows(t *testing.T) {
	asked := func(options []menu.Option, marked []string) menu.Question {
		return menu.Question{Key: "view", Kind: menu.View, Tabs: []menu.Tab{{Name: "First", Options: []menu.Option{{Value: "x"}}}, {Name: "Second", Multi: true, Options: options, Marked: marked}}}
	}
	f, _ := press(newView(asked([]menu.Option{{Value: "old"}}, nil)), right, space)
	earlier := f.(view)

	v := newView(asked([]menu.Option{{Value: "old"}, {Value: "new"}}, []string{"new"})).keep(earlier)

	t2, l := v.current()
	// Require the tab the user is on and both marks
	if t2.Name != "Second" || !slices.Equal(l.marked(), []string{"old", "new"}) {
		t.Errorf("kept view on %s with marks %q, want Second with old and new", t2.Name, l.marked())
	}
}
