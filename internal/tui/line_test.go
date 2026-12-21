package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// edited is the line after the key presses and pastes.
func edited(l line, msgs ...tea.Msg) line {
	// Follow every message in turn
	for _, m := range msgs {
		l = l.Update(m)
	}
	return l
}

// Keys and a paste edit the line where the cursor stands, by character, by word and to either end.
func TestALineEditsAtItsCursor(t *testing.T) {
	left := tea.KeyPressMsg{Code: tea.KeyLeft}
	home := tea.KeyPressMsg{Code: tea.KeyHome}
	end := tea.KeyPressMsg{Code: tea.KeyEnd}
	backspace := tea.KeyPressMsg{Code: tea.KeyBackspace}
	del := tea.KeyPressMsg{Code: tea.KeyDelete}
	wordBack := tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl}
	toStart := tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	toEnd := tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl}

	cases := []struct {
		name string
		msgs []tea.Msg
		want string
	}{
		{"typed", keys("abc"), "abc"},
		{"typed before the end", keys("ac", left, "b"), "abc"},
		{"typed at the start", keys("bc", home, "a", end, "d"), "abcd"},
		{"backspace", keys("abcd", backspace), "abc"},
		{"delete under the cursor", keys("abxc", left, left, del), "abc"},
		{"word back", keys("one two ", wordBack), "one "},
		{"to the start", keys("one two", left, left, left, toStart), "two"},
		{"to the end", keys("one two", left, left, left, toEnd), "one "},
		{"pasted on one line", []tea.Msg{tea.PasteMsg{Content: "one\ntwo"}}, "one two"},
		{"pasted at the cursor", keys("ac", left, tea.PasteMsg{Content: "b"}), "abc"},
		{"pasted without control characters", []tea.Msg{tea.PasteMsg{Content: "a\x1b[31mb\x07c"}}, "a[31mbc"},
	}

	// Check every edit on a line of its own
	for _, c := range cases {
		// Report an edit that leaves another value
		if got := edited(line{}, c.msgs...).Value(); got != c.want {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
	}
}

// A line offers the rest of the first suggestion that goes on from it, and Tab takes the one it offers.
func TestALineCompletesToTheSuggestionItOffers(t *testing.T) {
	l := line{suggestions: []string{fixture.Host, fixture.OtherHost}}
	tab := tea.KeyPressMsg{Code: tea.KeyTab}
	next := tea.KeyPressMsg{Code: tea.KeyDown}

	first := edited(l, keys("ex", tab)...).Value()
	second := edited(l, keys("ex", next, tab)...).Value()
	none := edited(l, keys("zz", tab)...).Value()

	// Require the first match, the next one, and the line left as it is where nothing matches
	if first != fixture.Host || second != fixture.OtherHost || none != "zz" {
		t.Errorf("completed to %q, %q and %q, want %q, %q and zz", first, second, none, fixture.Host, fixture.OtherHost)
	}
}

// A hidden line draws a dot for every rune and none of what was typed.
func TestAHiddenLineDrawsDots(t *testing.T) {
	l := edited(line{hidden: true, width: 20}, keys(fixture.Secret)...)

	got := ansi.Strip(l.View())

	// Require a dot for every rune typed, the line holding the secret itself
	if strings.Count(got, "•") != len([]rune(fixture.Secret)) || strings.Trim(got, "• ") != "" || l.Value() != fixture.Secret {
		t.Errorf("hidden line draws %q, holds %q, want %d dots", got, l.Value(), len([]rune(fixture.Secret)))
	}
}

// A line longer than its width keeps the cursor in view and draws the width alone.
func TestALineKeepsItsCursorInView(t *testing.T) {
	l := edited(line{width: 5}, keys("abcdefghij")...)

	atEnd := ansi.Strip(l.View())
	l = edited(l, tea.KeyPressMsg{Code: tea.KeyHome})
	atStart := ansi.Strip(l.View())

	// Require the end in view after typing, the start after Home, each one cell wider than the width for the cursor
	if atEnd != "ghij  " || atStart != "abcde " {
		t.Errorf("drawn %q at the end and %q at the start, want %q and %q", atEnd, atStart, "ghij  ", "abcde ")
	}
}
