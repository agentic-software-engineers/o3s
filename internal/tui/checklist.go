package tui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/need"
)

// checklist takes one of a question's options whose needs the machine meets. The option the cursor rests on unfolds its
// needs, each a dot that is green where met and orange where missing, and the line below the list says what the row
// under the cursor is: an option's detail, what the machine has, or what to do about a missing need.
type checklist struct {
	q menu.Question
	// option is the option the cursor rests on or whose need it rests on, and need the need it rests on, -1 on the
	// option itself.
	option, need int
}

// newChecklist starts a checklist with the cursor on the question's default.
func newChecklist(q menu.Question) checklist {
	c := checklist{q: q, need: -1}
	// Start on the default where the question names one
	for i, o := range q.Options {
		// Rest on the option the default names
		if len(q.Default) > 0 && o.Value == q.Default[0] {
			c.option = i
		}
	}
	return c
}

// Update follows a key: the arrows move through the options and the unfolded needs, Enter takes an option whose needs
// are met or leads to its first missing need, and Esc steps back.
func (c checklist) Update(msg tea.Msg) (field, result, tea.Cmd) {
	k, isKey := msg.(tea.KeyPressMsg)
	// Keep the field as it is on anything but a key
	if !isKey {
		return c, result{}, nil
	}
	// Follow the key the user pressed
	switch k.String() {
	case "esc":
		return c, result{outcome: back}, nil
	case "enter":
		o := c.q.Options[c.option]
		// Take an option whose needs the machine meets
		if need.Missing(o.Needs) == nil {
			return c, result{outcome: answered, values: []string{o.Value}}, nil
		}
		c.need = missing(o.Needs)
	case "up":
		c = c.step(-1)
	case "down":
		c = c.step(1)
	}
	return c, result{}, nil
}

// missing is the index of the first need the machine misses.
func missing(needs []need.Need) int {
	// Look for the first missing need
	for i, n := range needs {
		// Take the first need the machine misses
		if !n.Met {
			return i
		}
	}
	return -1
}

// step moves the cursor one row up or down among the options and the needs of the option it rests on, staying on the
// first and the last row.
func (c checklist) step(by int) checklist {
	rows := c.rows()
	at := 0
	// Find the row the cursor rests on
	for i, r := range rows {
		// Take the row of the cursor
		if r == [2]int{c.option, c.need} {
			at = i
		}
	}
	next := rows[min(max(at+by, 0), len(rows)-1)]
	c.option, c.need = next[0], next[1]
	return c
}

// rows are the rows in view, each an option and a need, -1 on the option itself, the needs of the option the cursor
// rests on unfolded below it.
func (c checklist) rows() [][2]int {
	var rows [][2]int
	// List every option, and the needs of the focused one below it
	for i, o := range c.q.Options {
		rows = append(rows, [2]int{i, -1})
		// Unfold the needs of the option the cursor rests on
		if i == c.option {
			// List each of its needs on a row of its own
			for n := range o.Needs {
				rows = append(rows, [2]int{i, n})
			}
		}
	}
	return rows
}

// Head is the checklist's title and description.
func (c checklist) Head() page {
	return heading(c.q)
}

// View draws the options with the focused one's needs, and the line that says what the row under the cursor is.
func (c checklist) View(width, _ int) string {
	var lines []string
	// Draw every row in view
	for _, r := range c.rows() {
		focused := r == [2]int{c.option, c.need}
		lead := "  "
		// Point at the row the cursor rests on
		if focused {
			lead = pointer.Render("❯ ")
		}
		o := c.q.Options[r[0]]
		// Draw an option with its badge, and a need with its dot
		if r[1] < 0 {
			lines = append(lines, cut(lead+shown(o.Shown(), focused)+badge(o.Badge), width))
		} else {
			n := o.Needs[r[1]]
			lines = append(lines, cut(lead+"  "+dot(n.Met)+" "+shown(n.Name, focused), width))
		}
	}
	return strings.Join(append(lines, "", cut("  "+c.says(), width)), "\n")
}

// says is the line about the row under the cursor: an option's detail and what the machine has dimmed, and what to do
// about a missing need in the warning's color.
func (c checklist) says() string {
	o := c.q.Options[c.option]
	// Say what the option is where the cursor rests on it
	if c.need < 0 {
		return dim.Render(o.Detail)
	}
	n := o.Needs[c.need]
	// Say what the machine has for a met need
	if n.Met {
		return dim.Render(n.Says)
	}
	return warning.Render(n.Says)
}

// shown is a row's name, marked where the cursor rests on it.
func shown(name string, focused bool) string {
	// Mark the name under the cursor
	if focused {
		return marked.Render(name)
	}
	return name
}

// badge is an option's lit badge after its label, and nothing where it has none.
func badge(text string) string {
	// Leave out an absent badge
	if text == "" {
		return ""
	}
	return "  " + tabOn.Render(" "+text+" ")
}

// dot is a need's state: green where met, orange where missing.
func dot(met bool) string {
	// Draw a met need's dot green
	if met {
		return added.Render("●")
	}
	return warning.Render("●")
}

// Fit leaves the checklist as it is, since it shows every row it has.
func (c checklist) Fit(_, _ int) field {
	return c
}

// Keys are the keys of a checklist.
func (c checklist) Keys() []key.Binding {
	return []key.Binding{keyMove, keySelect, keyBack}
}
