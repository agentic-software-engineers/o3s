package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// keyEdit names Enter on a review's row, which edits the row's value in place.
var keyEdit = bind("enter", "edit", "enter")

// review shows the values a change takes, each on its own row, and the action that takes the change. Enter edits the
// highlighted row by its question, and takes the action on the action's row, which its key takes from any row.
type review struct {
	q menu.Question
	// cursor is the highlighted row, the action's row standing past the values.
	cursor int
}

// newReview starts a review on the action, on its first row where the action takes something away, and on the row its
// default names where the user comes back from editing it.
func newReview(q menu.Question) review {
	r := review{q: q, cursor: len(q.Rows)}
	// Start off the action of a removal
	if q.Action.Removes && len(q.Rows) > 0 {
		r.cursor = 0
	}
	// Start on the row the user edited
	if len(q.Default) > 0 {
		// Take the row that edits the question the default names
		if i := slices.IndexFunc(q.Rows, func(row menu.Row) bool { return row.Edit == q.Default[0] }); i >= 0 {
			r.cursor = i
		}
	}
	return r
}

// actionKey is the key that takes a review's action, the first letter of its verb.
func actionKey(a menu.Action) string {
	return strings.ToLower(a.Verb[:1])
}

// Update follows a key: the arrows move between the rows and the action, Enter edits a row or takes the action, the
// action's key takes it at once, Esc steps back.
func (r review) Update(msg tea.Msg) (field, result, tea.Cmd) {
	k, isKey := msg.(tea.KeyPressMsg)
	// Keep the field as it is on anything but a key
	if !isKey {
		return r, result{}, nil
	}
	// Follow the key the user pressed
	switch k.String() {
	case "esc":
		return r, result{outcome: back}, nil
	case "up":
		r.cursor = max(r.cursor-1, 0)
	case "down":
		r.cursor = min(r.cursor+1, len(r.q.Rows))
	case "enter":
		// Take the action on its row
		if r.cursor == len(r.q.Rows) {
			return r, result{outcome: answered, values: []string{yes}}, nil
		}
		// Edit a row whose value the user gave
		if edit := r.q.Rows[r.cursor].Edit; edit != "" {
			return r, result{outcome: editRow, values: []string{edit}}, nil
		}
	case actionKey(r.q.Action):
		return r, result{outcome: answered, values: []string{yes}}, nil
	}
	return r, result{}, nil
}

// Head is the review's title and description.
func (r review) Head() page {
	return heading(r.q)
}

// View draws every row with its label, its value and its state lined up, the highlighted one pointed at and lit, then
// the action with the line that says what it does.
func (r review) View(width, _ int) string {
	labels, values := ansi.StringWidth(r.q.Action.Verb), 0
	// Measure the widest label and value
	for _, row := range r.q.Rows {
		labels, values = max(labels, ansi.StringWidth(row.Label)), max(values, ansi.StringWidth(row.Value))
	}
	lines := make([]string, 0, len(r.q.Rows)+2)
	// Draw every row
	for i, row := range r.q.Rows {
		label, value := dim.Render(pad(row.Label, labels)), row.Value
		// Light the highlighted row
		if i == r.cursor {
			label, value = marked.Render(pad(row.Label, labels)), marked.Render(row.Value)
		}
		line := r.mark(i) + label + "   " + value
		// Line up the state after the values
		if row.State != "" {
			line += strings.Repeat(" ", values-ansi.StringWidth(row.Value)) + "   " + stateStyle(row.State).Render(row.State)
		}
		lines = append(lines, cut(line, width))
	}
	// Set the action apart from the rows
	if len(r.q.Rows) > 0 {
		lines = append(lines, "")
	}
	act := r.mark(len(r.q.Rows)) + title.Render(pad(r.q.Action.Verb, labels)) + "   " + dim.Render(r.q.Action.Note)
	return strings.Join(append(lines, cut(act, width)), "\n")
}

// mark is the pointer before the highlighted row, and the room it takes before every other.
func (r review) mark(i int) string {
	// Point at the highlighted row
	if i == r.cursor {
		return pointer.Render("❯ ")
	}
	return "  "
}

// stateStyle colors a state by its mark, a value that holds kept apart from one that waits.
func stateStyle(state string) lipgloss.Style {
	// Color a value that holds
	if strings.HasPrefix(state, "✓") {
		return added
	}
	return warning
}

// Keys are the keys of a review: moving, Enter on a row that edits, the action's key, and Esc.
func (r review) Keys() []key.Binding {
	keys := []key.Binding{keyMove}
	// Name Enter as editing on a row the user edits
	if r.cursor < len(r.q.Rows) && r.q.Rows[r.cursor].Edit != "" {
		keys = append(keys, keyEdit)
	}
	k := actionKey(r.q.Action)
	return append(keys, action(k, strings.ToLower(r.q.Action.Verb)), keyBack)
}

// Fit leaves the review as it is, since it shows every row it has.
func (r review) Fit(_, _ int) field {
	return r
}
