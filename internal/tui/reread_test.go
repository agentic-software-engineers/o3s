package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// changing is an app on a home the test changes beside it, the home read anew on every reading.
func changing(t *testing.T) (model, *menu.Home) {
	t.Helper()
	h := homeNamed(t, "running")
	m := newModel(t.Context(), Config{Home: func(context.Context) menu.Home { return h }, Runner: Process{}})
	m.width, m.height = usualWidth, usualHeight
	m, _ = settle(m, m.Init())
	return m, &h
}

// shows reports whether a line of the screen holds the text.
func shows(m model, text string) bool {
	return slices.ContainsFunc(screen(m), func(l string) bool { return strings.Contains(l, text) })
}

// A change beside the menu shows on the main menu once the caller tells the app, without a key pressed.
func TestTheMainMenuShowsAChangeBesideIt(t *testing.T) {
	m, h := changing(t)
	h.Hosts = h.Hosts[:1]

	m, _ = drive(m, rereadMsg{})

	// Require the host count the changed home holds
	if !shows(m, "· 1 allowed") {
		t.Errorf("screen after the change:\n%s\nwant 1 host allowed", strings.Join(screen(m), "\n"))
	}
}

// A change beside the menu leaves a dialog under way as it stands, so the user keeps every answer given.
func TestADialogUnderWayKeepsItsAnswers(t *testing.T) {
	m, h := changing(t)
	m = answer(t, m, []string{"firewall"})
	m = answer(t, m, []string{"Allowed", "+add"})
	before := m.answers
	h.Hosts = h.Hosts[:1]

	m, _ = drive(m, rereadMsg{})

	// Require the answers as they stood
	if !slices.EqualFunc(before, m.answers, func(a, b menu.Answer) bool { return slices.Equal(a.Values, b.Values) }) {
		t.Errorf("answers after the change = %v, want %v", m.answers, before)
	}
}

// A change beside the menu during a dialog shows once the user steps back to the view.
func TestAChangeDuringADialogShowsBackAtTheView(t *testing.T) {
	m, h := changing(t)
	m = answer(t, m, []string{"firewall"})
	m = answer(t, m, []string{"Allowed", "+add"})
	h.Hosts = h.Hosts[:1]
	m, _ = drive(m, rereadMsg{})

	m, _ = drive(m, esc)

	// Require the one host the changed home holds on the view
	if got := len(m.home.Hosts); got != 1 {
		t.Errorf("view after stepping back shows a home of %d hosts, want 1:\n%s", got, strings.Join(screen(m), "\n"))
	}
}
