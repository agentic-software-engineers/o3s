package tui

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// Keys the tests press.
var (
	space = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	enter = tea.KeyPressMsg{Code: tea.KeyEnter}
	esc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	down  = tea.KeyPressMsg{Code: tea.KeyDown}
	right = tea.KeyPressMsg{Code: tea.KeyRight}
	ctrlC = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
)

// typed is the key presses of a text, one per character.
func typed(s string) []tea.Msg {
	var out []tea.Msg
	// Press every character in turn
	for _, r := range s {
		out = append(out, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return out
}

// keys joins key presses and typed texts into one sequence.
func keys(parts ...any) []tea.Msg {
	var out []tea.Msg
	// Take every part as a key or a typed text
	for _, p := range parts {
		// Type a text, or press a key
		if s, isText := p.(string); isText {
			out = append(out, typed(s)...)
		} else {
			out = append(out, p.(tea.Msg))
		}
	}
	return out
}

// Ports as a question offers them, the one a host opens by default and both a host may open.
var (
	port      = strconv.Itoa(fixture.Port)
	bothPorts = strconv.Itoa(fixture.OtherPort) + "," + port
)

// The footer shows every key at every width a hint fits, breaking onto further lines that each fit the width.
func TestFooterShowsEveryKeyAtEveryWidth(t *testing.T) {
	bindings := []key.Binding{keyMove, keySwitch, keyPick, keySearch, keySelect, keyBack}

	// Check every width from the widest hint to the usual screen
	for width := len(widestHint); width <= usualWidth; width++ {
		got := stripped(footer(width, true, bindings))

		// Report a line wider than its screen, or cut at the edge
		for line := range strings.SplitSeq(got, "\n") {
			// Require the line within the width and whole
			if ansi.StringWidth(line) > width || strings.HasSuffix(line, "…") {
				t.Errorf("footer(%d) holds %q", width, line)
			}
		}
		// Report a key the footer leaves out
		for _, b := range bindings {
			// Require the key with its action
			if !strings.Contains(got, b.Help().Key+" "+b.Help().Desc) {
				t.Errorf("footer(%d) = %q lacks %q", width, got, b.Help().Key)
			}
		}
	}
}

// widestHint is the widest hint of the keys the footer tests show.
const widestHint = "enter select"

// The rows of hints the room counts are the lines the footer draws, at every width down to one narrower than a hint,
// so the room is known without drawing the hints.
func TestTheRoomCountsTheLinesTheFooterDraws(t *testing.T) {
	bindings := []key.Binding{keyMove, keySwitch, keyPick, keySearch, keySelect, keyBack}

	// Check every width from a single column to the usual screen
	for width := 1; width <= usualWidth; width++ {
		var want []string
		// Write every row as the footer draws it, cut at the edge
		for _, row := range hintRows(width, bindings) {
			var hints []string
			// Write every key of the row with its action
			for _, b := range row {
				hints = append(hints, b.Help().Key+" "+b.Help().Desc)
			}
			want = append(want, ansi.Truncate(strings.Join(hints, hintSeparator), width, "…"))
		}

		// Require the footer's lines to be the rows
		if diff := cmp.Diff(want, strings.Split(stripped(footer(width, true, bindings)), "\n")); diff != "" {
			t.Errorf("footer(%d) (-rows +drawn):\n%s", width, diff)
		}
	}
}

// A footer narrower than a hint cuts that hint alone at the edge, on a line of its own, and keeps every other key
// whole.
func TestFooterCutsAHintWiderThanTheScreenAlone(t *testing.T) {
	bindings := []key.Binding{keyMove, keySwitch, keyPick, keySearch, keySelect, keyBack}
	width := len(widestHint) - 1

	lines := strings.Split(stripped(footer(width, true, bindings)), "\n")

	// Require every line within the width, the widest hint cut on a line of its own
	if !slices.Contains(lines, "enter sele…") || slices.ContainsFunc(lines, func(l string) bool {
		return ansi.StringWidth(l) > width || strings.Contains(l, " · ") && strings.HasSuffix(l, "…")
	}) {
		t.Errorf("footer(%d) = %q", width, lines)
	}
}

// The hints name the keys in one order on every screen, whatever order the screen hands them in.
func TestTheHintsNameTheKeysInOneOrder(t *testing.T) {
	bindings := []key.Binding{keyBack, keySelect, keyType, keyMove}

	got := stripped(footer(usualWidth, true, bindings))

	// Require moving first, then typing, then Enter and Esc
	if want := "↑/↓ move · type to search · enter select · esc back"; got != want {
		t.Errorf("footer() = %q, want %q", got, want)
	}
}

// A hint draws its key in the accent text of the screen's background and its action dim.
func TestAHintDrawsItsKeyInTheAccentAndItsActionDim(t *testing.T) {
	// Check a dark screen and a light one
	for _, dark := range []bool{true, false} {
		line := footer(usualWidth, dark, []key.Binding{keyBack})

		// Require the key in the accent and the action dim
		if want := accentText(dark).Render("esc") + " " + dim.Render("back"); line != want {
			t.Errorf("footer(dark %v) = %q, want %q", dark, line, want)
		}
	}
}
