package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// keyEdit names Enter on a review's row, which edits the row's value in place.
var keyEdit = bind("enter", "edit", "enter")

// typedLabel labels the row a removal that loses data takes the name typed back on.
const typedLabel = "Name"

// review shows the values a change takes, each on its own row, and the action that takes the change. The cursor moves
// between the rows the user edits and the action. Enter edits the highlighted row by its question and takes the action
// on its own row, which its key takes from any row. A removal that loses data takes the name typed back on its last
// row instead, and Enter takes the action once the name matches.
type review struct {
	q menu.Question
	// cursor is the highlighted row, the action's row standing past the values.
	cursor int
	// name is the name typed back where the action asks for one.
	name line
}

// newReview starts a review on its action, and on the row its default names where the user comes back from editing
// it.
func newReview(q menu.Question) review {
	r := review{q: q, cursor: len(q.Rows), name: line{styles: textStyles(true)}}
	// Start on the row the user edited
	if len(q.Default) > 0 {
		// Take the row that edits the question the default names
		if i := slices.IndexFunc(q.Rows, func(row menu.Row) bool { return row.Edit != "" && row.Edit == q.Default[0] }); i >= 0 {
			r.cursor = i
		}
	}
	return r
}

// actionKey is the key that takes a review's action, the first letter of its verb.
func actionKey(a menu.Action) string {
	return strings.ToLower(a.Verb[:1])
}

// typing reports whether the review takes a name typed back before its action.
func (r review) typing() bool {
	return r.q.Action.Typed != ""
}

// matches reports whether the name typed back is the one the action asks for.
func (r review) matches() bool {
	return strings.TrimSpace(r.name.Value()) == r.q.Action.Typed
}

// stops are the rows the cursor rests on: every row the user edits, then the action.
func (r review) stops() []int {
	var out []int
	// Take every row the user edits
	for i, row := range r.q.Rows {
		// Take a row with a question to edit
		if row.Edit != "" {
			out = append(out, i)
		}
	}
	return append(out, len(r.q.Rows))
}

// Update follows a key: the arrows move between the rows the user edits and the action, Enter edits a row or takes the
// action, the action's key takes it at once, Esc steps back. Where the action asks for the name typed back, every
// other key edits the name.
func (r review) Update(msg tea.Msg) (field, result, tea.Cmd) {
	// Take the name typed back where the action asks for it
	if r.typing() {
		return r.typed(msg)
	}
	k, isKey := msg.(tea.KeyPressMsg)
	// Keep the field as it is on anything but a key
	if !isKey {
		return r, result{}, nil
	}
	stops := r.stops()
	at := slices.Index(stops, r.cursor)
	// Follow the key the user pressed
	switch k.String() {
	case "esc":
		return r, result{outcome: back}, nil
	case "up":
		r.cursor = stops[max(at-1, 0)]
	case "down":
		r.cursor = stops[min(at+1, len(stops)-1)]
	case "enter":
		// Take the action on its row, and edit any other
		if r.cursor == len(r.q.Rows) {
			return r, result{outcome: answered, values: []string{yes}}, nil
		}
		return r, result{outcome: editRow, values: []string{r.q.Rows[r.cursor].Edit}}, nil
	case actionKey(r.q.Action):
		return r, result{outcome: answered, values: []string{yes}}, nil
	}
	return r, result{}, nil
}

// typed follows a key on a review that asks for the name typed back: Enter takes the action once the name matches,
// Esc steps back, and every other key edits the name.
func (r review) typed(msg tea.Msg) (field, result, tea.Cmd) {
	// Follow the keys that end the review
	if k, isKey := msg.(tea.KeyPressMsg); isKey {
		// Follow the key the user pressed
		switch k.String() {
		case "esc":
			return r, result{outcome: back}, nil
		case "enter":
			// Take the action once the name matches
			if r.matches() {
				return r, result{outcome: answered, values: []string{yes, r.q.Action.Typed}}, nil
			}
			return r, result{}, nil
		}
	}
	// Draw for the background the terminal names
	if bg, isBackground := msg.(tea.BackgroundColorMsg); isBackground {
		r.name.styles = textStyles(bg.IsDark())
		return r, result{}, nil
	}
	r.name = r.name.Update(msg)
	return r, result{}, nil
}

// Head is the review's title and description.
func (r review) Head() page {
	return heading(r.q)
}

// View draws every row with its label, its value and its state lined up, the highlighted one pointed at and lit, the
// name typed back where the action asks for it, then the action with the line that says what it does.
func (r review) View(width, _ int) string {
	labels, values := ansi.StringWidth(r.q.Action.Verb), 0
	// Measure the widest label and value
	for _, row := range r.q.Rows {
		labels, values = max(labels, ansi.StringWidth(row.Label)), max(values, ansi.StringWidth(row.Value))
	}
	// Make room for the label of the name typed back
	if r.typing() {
		labels = max(labels, len(typedLabel))
	}
	lines := make([]string, 0, len(r.q.Rows)+3)
	// Draw every row
	for i, row := range r.q.Rows {
		label, value := dim.Render(pad(row.Label, labels)), row.Value
		// Light the highlighted row
		if i == r.cursor && !r.typing() {
			label, value = marked.Render(pad(row.Label, labels)), marked.Render(row.Value)
		}
		line := r.mark(i) + label + "   " + value
		// Line up the state after the values
		if row.State != "" {
			line += strings.Repeat(" ", values-ansi.StringWidth(row.Value)) + "   " + stateView(row.State)
		}
		lines = append(lines, cut(line, width))
	}
	// Take the name typed back as the last row
	if r.typing() {
		lines = append(lines, cut(pointer.Render("❯ ")+marked.Render(pad(typedLabel, labels))+"   "+r.nameView(width-labels-6), width))
	}
	// Set the action apart from the rows
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	verb := title.Render(pad(r.q.Action.Verb, labels))
	// Dim the action until the name typed back matches
	if r.typing() && !r.matches() {
		verb = dim.Render(pad(r.q.Action.Verb, labels))
	}
	mark := "  "
	// Point at the action where it takes no name
	if !r.typing() && r.cursor == len(r.q.Rows) {
		mark = pointer.Render("❯ ")
	}
	return strings.Join(append(lines, cut(mark+verb+"   "+dim.Render(r.q.Action.Note), width)), "\n")
}

// nameView draws the name typed back within the width, and while it is empty a line that says what to type.
func (r review) nameView(width int) string {
	// Say what to type while the line is empty
	if r.name.Value() == "" {
		return dim.Render("type " + r.q.Action.Typed + " to " + strings.ToLower(r.q.Action.Verb))
	}
	r.name.SetWidth(max(width, minFieldWidth))
	return r.name.View()
}

// mark is the pointer before the highlighted row, and the room it takes before every other.
func (r review) mark(i int) string {
	// Point at the highlighted row
	if i == r.cursor && !r.typing() {
		return pointer.Render("❯ ")
	}
	return "  "
}

// Keys are the keys of a review: moving where a row edits, Enter on a row that edits, the action's key, and Esc, or
// Enter taking the action once the name typed back matches.
func (r review) Keys() []key.Binding {
	verb := strings.ToLower(r.q.Action.Verb)
	// Name Esc alone while the name typed back differs, since Enter takes nothing yet
	if r.typing() && !r.matches() {
		return []key.Binding{keyBack}
	}
	// Name Enter as the action once the name typed back matches
	if r.typing() {
		return []key.Binding{action("enter", verb), keyBack}
	}
	var keys []key.Binding
	// Name moving where a row edits
	if len(r.stops()) > 1 {
		keys = append(keys, keyMove)
	}
	// Name Enter as editing on a row the user edits
	if r.cursor < len(r.q.Rows) {
		keys = append(keys, keyEdit)
	}
	k := actionKey(r.q.Action)
	return append(keys, action(k, verb), keyBack)
}

// Fit leaves the review as it is, since it shows every row it has.
func (r review) Fit(_, _ int) field {
	return r
}

// Escape steps back, with the name typed back or without.
func (review) Escape() outcome {
	return back
}
