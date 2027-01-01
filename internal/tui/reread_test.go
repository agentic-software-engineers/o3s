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
	m := appOn(t, Config{Home: func(context.Context) menu.Home { return h }, Runner: Process{}})
	m.width, m.height = usualWidth, usualHeight
	m, _ = settle(m, m.Init())
	return m, &h
}

// A change beside the menu shows on the home view once the caller tells the app, without a key pressed.
func TestTheMainMenuShowsAChangeBesideIt(t *testing.T) {
	m, h := changing(t)
	h.OnMachine = true

	m, _ = drive(m, rereadMsg{})

	shown := screen(m)
	// Require the parts the changed home offers, its cage left to a machine home
	if slices.ContainsFunc(shown, func(l string) bool { return strings.HasPrefix(l, "  The cage") }) || !slices.ContainsFunc(shown, func(l string) bool { return strings.Contains(l, "Hosts") }) {
		t.Errorf("screen after the change:\n%s\nwant the parts without the cage", strings.Join(shown, "\n"))
	}
}

// A change beside the menu leaves a dialog under way as it stands, so the user keeps every answer given.
func TestADialogUnderWayKeepsItsAnswers(t *testing.T) {
	m, h := changing(t)
	m, _ = drive(toTab(t, m, m.field.(view), "Hosts"), enter)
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
	m, _ = drive(toTab(t, m, m.field.(view), "Hosts"), enter)
	h.Hosts = h.Hosts[:1]
	m, _ = drive(m, rereadMsg{})

	m, _ = drive(m, esc)

	// Require the one host the changed home holds on the view
	if got := len(m.home.Hosts); got != 1 {
		t.Errorf("view after stepping back shows a home of %d hosts, want 1:\n%s", got, strings.Join(screen(m), "\n"))
	}
}
