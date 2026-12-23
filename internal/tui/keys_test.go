package tui

import (
	"strconv"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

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

// The footer fits every width, leaving out the keys past its edge, as the screen it closes does.
func TestFooterFitsEveryWidth(t *testing.T) {
	bindings := []key.Binding{keyMove, keySwitch, keyPick, keySearch, keySelect, keyBack}

	// Check every width from one cell to the usual screen
	for width := 1; width <= usualWidth; width++ {
		// Report a footer wider than its screen
		if got := ansi.StringWidth(footer(width, true, bindings)); got > width {
			t.Errorf("footer(%d) is %d wide", width, got)
		}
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
