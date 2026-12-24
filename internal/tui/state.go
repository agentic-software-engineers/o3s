package tui

import (
	"slices"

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
	status.Invalid:    {"✗", removed},
	status.Loading:    {turningMark, dim},
	status.Missing:    {"✗", removed},
	status.Pending:    {"·", dim},
	status.Ready:      {"✓", added},
	status.Running:    {"●", added},
	status.Set:        {"✓", added},
	status.Stopped:    {"●", dim},
	status.Unfinished: {"!", warning},
	status.Unknown:    {"!", warning},
	status.Valid:      {"✓", added},
	status.Waiting:    {"!", warning},
	status.Working:    {turningMark, marked},
}

// turningMark holds the place of the spinner's current frame, which the screen draws in the accent as it shows.
const turningMark = "\ue000"

// stateView draws a state as its symbol and its word, in the state's color, the spinner's place apart for its own.
func stateView(w status.Word) string {
	l := looks[w]
	// Leave the spinner's place outside the word's color
	if l.symbol == turningMark {
		return turningMark + " " + l.color.Render(string(w))
	}
	return l.color.Render(l.symbol + " " + string(w))
}

// loads reports whether a question shows something loading, beside an option, in a column or as a fact.
func loads(q menu.Question) bool {
	options := slices.Clone(q.Options)
	// Take the options of every tab
	for _, t := range q.Tabs {
		options = append(options, t.Options...)
	}
	// Look at every option and its columns
	for _, o := range options {
		// Report an option or a column that loads
		if o.State == status.Loading || slices.ContainsFunc(o.Columns, func(c menu.Cell) bool { return c.State == status.Loading }) {
			return true
		}
	}
	return slices.ContainsFunc(q.Facts, func(f menu.Fact) bool { return f.State == status.Loading })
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
