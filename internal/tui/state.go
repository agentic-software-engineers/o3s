package tui

import (
	"regexp"
	"slices"

	"charm.land/lipgloss/v2"

	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// look is how a state shows beside its word: the symbol before it, and the color both take. An accented look takes
// the accent text of the screen's background instead, which the screen fills in as it shows.
type look struct {
	symbol   string
	color    lipgloss.Style
	accented bool
}

// looks are the symbol and color of every state, the one place they are set. The word carries the state, so the
// screen reads the same without color.
var looks = map[status.Word]look{
	status.Absent:        {symbol: "!", color: warning},
	status.Allowed:       {symbol: "✓", color: added},
	status.Denied:        {symbol: "✗", color: removed},
	status.Done:          {symbol: "✓", color: added},
	status.Ended:         {symbol: "●", color: dim},
	status.Expired:       {symbol: "!", color: warning},
	status.Expiring:      {symbol: "!", color: warning},
	status.Failed:        {symbol: "✗", color: removed},
	status.Forwarded:     {symbol: "!", color: warning},
	status.Privileged:    {symbol: "!", color: removed},
	status.Installed:     {symbol: "✓", color: added},
	status.Invalid:       {symbol: "✗", color: removed},
	status.Loading:       {symbol: turningMark, color: dim},
	status.Missing:       {symbol: "✗", color: removed},
	status.More:          {symbol: "!", color: warning},
	status.NotSignedIn:   {symbol: "!", color: warning},
	status.Off:           {symbol: "●", color: dim},
	status.Passthrough:   {symbol: "!", color: warning},
	status.Pending:       {symbol: "·", color: dim},
	status.Ready:         {symbol: "✓", color: added},
	status.RightsUnknown: {symbol: "?", color: dim},
	status.Running:       {symbol: "●", color: added},
	status.Set:           {symbol: "✓", color: added},
	status.SignedIn:      {symbol: "✓", color: added},
	status.Stopped:       {symbol: "●", color: dim},
	status.Unfinished:    {symbol: "!", color: warning},
	status.Unknown:       {symbol: "!", color: warning},
	status.Urgent:        {symbol: "!", color: removed},
	status.Valid:         {symbol: "✓", color: added},
	status.Waiting:       {symbol: "!", color: warning},
	status.Working:       {symbol: turningMark, accented: true},
}

// turningMark holds the place of the spinner's current frame, which the screen draws in the accent as it shows.
const turningMark = "\ue000"

// accentOpen and accentClose hold the place of the accent around a text, which the screen draws in the accent text of
// its background as it shows.
const (
	accentOpen  = "\ue001"
	accentClose = "\ue002"
)

// accentSpan finds a text held in the accent's place.
var accentSpan = regexp.MustCompile(accentOpen + "([^" + accentClose + "]*)" + accentClose)

// inAccent holds the accent's place around a text.
func inAccent(s string) string {
	return accentOpen + s + accentClose
}

// accented draws every text held in the accent's place in the accent text of the screen's background.
func accented(line string, dark bool) string {
	return accentSpan.ReplaceAllStringFunc(line, func(span string) string {
		return accentText(dark).Render(accentSpan.FindStringSubmatch(span)[1])
	})
}

// stateView draws a state as its symbol and its word, in the state's color, the spinner's place apart for its own.
func stateView(w status.Word) string {
	l := looks[w]
	// Hold the accent's place around the word of an accented look, beside its symbol
	if l.accented {
		return l.symbol + " " + inAccent(string(w))
	}
	// Leave the spinner's place outside the word's color
	if l.symbol == turningMark {
		return turningMark + " " + l.color.Render(string(w))
	}
	return l.color.Render(l.symbol + " " + string(w))
}

// loads reports whether a question shows something loading, in a column or as a fact.
func loads(q menu.Question) bool {
	options := slices.Clone(q.Options)
	// Take the options of every tab
	for _, t := range q.Tabs {
		options = append(options, t.Options...)
	}
	// Look at every option's columns
	for _, o := range options {
		// Report a column that loads
		if slices.ContainsFunc(o.Columns, func(c menu.Cell) bool { return c.State == status.Loading }) {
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
