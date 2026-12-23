package tui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/need"
)

// checklist takes one of a question's options whose needs the machine meets. Every option shows its needs below it,
// each a mark, its name and what the machine has or what to do on a row of its own, so the rows read the same without
// color, and the line below the list says what the option under the cursor is.
type checklist struct {
	q menu.Question
	// option is the option the cursor rests on.
	option int
}

// newChecklist starts a checklist with the cursor on the question's default.
func newChecklist(q menu.Question) checklist {
	c := checklist{q: q}
	// Start on the default where the question names one
	for i, o := range q.Options {
		// Rest on the option the default names
		if len(q.Default) > 0 && o.Value == q.Default[0] {
			c.option = i
		}
	}
	return c
}

// Update follows a key: the arrows move through the options, Enter takes an option whose needs are met, and Esc steps
// back.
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
	case "up":
		c.option = max(c.option-1, 0)
	case "down":
		c.option = min(c.option+1, len(c.q.Options)-1)
	}
	return c, result{}, nil
}

// Head is the checklist's title and description.
func (c checklist) Head() page {
	return heading(c.q)
}

// needGap sets a need's name apart from what the machine has or what to do.
const needGap = "   "

// View draws every option with its needs and the line that says what the option under the cursor is, and where they
// run taller than the room, the options around the one under the cursor with all of its needs, the line below left out
// first.
func (c checklist) View(width, height int) string {
	var lines []string
	// at is where each option's rows start, and the end of the last option's rows last
	at := make([]int, 0, len(c.q.Options)+1)
	// Draw every option and its needs
	for i := range c.q.Options {
		at = append(at, len(lines))
		lines = append(lines, c.rows(i, width)...)
	}
	at = append(at, len(lines))
	// Keep the line that says what the option is where the room holds it
	if len(lines)+2 <= height || height <= 0 {
		return strings.Join(append(lines, "", cut("  "+dim.Render(c.q.Options[c.option].Detail), width)), "\n")
	}
	top := 0
	// Start at a later option until the one under the cursor shows whole
	for top < c.option && at[c.option+1]-at[top] > height {
		top++
	}
	return strings.Join(lines[at[top]:min(len(lines), at[top]+height)], "\n")
}

// rows draws an option with its badge, and below it every need, its words broken under them where they run long.
func (c checklist) rows(i, width int) []string {
	o := c.q.Options[i]
	lead := "  "
	// Point at the option the cursor rests on
	if i == c.option {
		lead = pointer.Render("❯ ")
	}
	rows := []string{cut(lead+shown(o.Shown(), i == c.option)+badge(o.Badge), width)}
	names := c.nameWidth()
	// Draw every need on a row of its own
	for _, n := range o.Needs {
		row := "    " + mark(n.Met) + " " + n.Name + strings.Repeat(" ", names-ansi.StringWidth(n.Name)) + needGap
		hang := ansi.StringWidth(row)
		says := strings.Split(ansi.Wrap(n.Says, max(width-hang, 1), ""), "\n")
		// Set every line of the words under the first
		for j, l := range says {
			// Hang a further line under the words
			if j > 0 {
				row = strings.Repeat(" ", hang)
			}
			rows = append(rows, cut(row+needWords(n.Met).Render(l), width))
		}
	}
	return rows
}

// nameWidth is the width of the longest need's name across every option, so the words line up below one another.
func (c checklist) nameWidth() int {
	widest := 0
	// Measure every need of every option
	for _, o := range c.q.Options {
		// Measure every need's name
		for _, n := range o.Needs {
			widest = max(widest, ansi.StringWidth(n.Name))
		}
	}
	return widest
}

// mark is a need's state: a tick where met and a cross where missing, colored to match.
func mark(met bool) string {
	// Tick a met need
	if met {
		return added.Render("✓")
	}
	return warning.Render("✗")
}

// needWords are the style of what a need says: dim where the machine has it, the warning's color for what to do.
func needWords(met bool) lipgloss.Style {
	// Dim what the machine has
	if met {
		return dim
	}
	return warning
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

// Fit leaves the checklist as it is, since it draws to the room it gets.
func (c checklist) Fit(_, _ int) field {
	return c
}

// Keys are the keys of a checklist.
func (c checklist) Keys() []key.Binding {
	return []key.Binding{keyMove, keySelect, keyBack}
}
