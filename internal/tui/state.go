package tui

import (
	"charm.land/lipgloss/v2"

	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// look is how a state shows beside its word: the symbol before it, and the color both take.
type look struct {
	symbol string
	color  lipgloss.Style
}

// looks are the symbol and color of every state, the one place they are set. The word carries the state, so the
// screen reads the same without color.
var looks = map[status.Word]look{
	status.Absent:     {"!", warning},
	status.Done:       {"✓", added},
	status.Expired:    {"!", warning},
	status.Failed:     {"✗", removed},
	status.Installed:  {"✓", added},
	status.Missing:    {"✗", removed},
	status.Running:    {"●", added},
	status.Set:        {"✓", added},
	status.Stopped:    {"●", dim},
	status.Unfinished: {"!", warning},
	status.Unknown:    {"!", warning},
	status.Waiting:    {"!", warning},
}

// stateView draws a state as its symbol and its word, in the state's color.
func stateView(w status.Word) string {
	l := looks[w]
	return l.color.Render(l.symbol + " " + string(w))
}

// cellView draws a cell: its value, then its state.
func cellView(c menu.Cell) string {
	// Draw a cell without a state as its value
	if c.State == "" {
		return c.Value
	}
	// Draw a cell without a value as its state
	if c.Value == "" {
		return stateView(c.State)
	}
	return c.Value + " " + stateView(c.State)
}
