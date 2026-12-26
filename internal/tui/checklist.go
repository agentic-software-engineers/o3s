package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// checklist takes one of a question's options whose needs the machine meets. Every option shows its needs below it,
// each on a row of its own with its name, what the machine has and its state, or its state and what to do, so the rows
// read the same without color, and the option under the cursor says what it is directly under its row, as in every
// list.
type checklist struct {
	q menu.Question
	list
}

// newChecklist starts a checklist with the cursor on the question's default.
func newChecklist(q menu.Question) checklist {
	c := checklist{q: q, options: q.Options}
	// Start on the default where the question names one
	if len(q.Default) > 0 {
		c.cursor = max(slices.IndexFunc(q.Options, func(o menu.Option) bool { return o.Value == q.Default[0] }), 0)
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
		// Take an option whose needs the machine meets
		if o, ok := c.highlighted(); ok && need.Missing(o.Needs) == nil {
			return c, result{outcome: answered, values: []string{o.Value}}, nil
		}
	default:
		c.move(k.String(), k.Text, false)
	}
	return c, result{}, nil
}

// Head is the checklist's title and description.
func (c checklist) Head() page {
	return heading(c.q)
}

// needGap sets a need's name apart from what the machine has or what to do.
const needGap = "   "

// View draws every option with its needs, the option under the cursor saying what it is directly under its row, and
// where they run taller than the room, the options around the one under the cursor with all of its needs, the line
// that says what it is left out where the option and its needs lack room for it.
func (c checklist) View(width, height int) string {
	lines, at := c.lines(width, true)
	// Leave out the line that says what the option is where the option under the cursor and its needs fill the room
	if height > 0 && at[c.cursor+1]-at[c.cursor] > height {
		lines, at = c.lines(width, false)
	}
	// Show every row where the room holds them
	if len(lines) <= height || height <= 0 {
		return strings.Join(lines, "\n")
	}
	top := 0
	// Start at a later option until the one under the cursor shows whole
	for top < c.cursor && at[c.cursor+1]-at[top] > height {
		top++
	}
	return strings.Join(lines[at[top]:min(len(lines), at[top]+height)], "\n")
}

// lines draws every option with its needs, and where detailed the line that says what the option under the cursor is,
// and hands back where each option's rows start, the end of the last option's rows last.
func (c checklist) lines(width int, detailed bool) ([]string, []int) {
	var lines []string
	at := make([]int, 0, len(c.options)+1)
	label, _ := widths(c.options, nil)
	// Draw every option and its needs
	for i, o := range c.options {
		at = append(at, len(lines))
		lines = append(lines, c.row(o, i, i == c.cursor, detailed, label, nil, width)...)
		lines = append(lines, c.needs(o, width)...)
	}
	return lines, append(at, len(lines))
}

// needs draws every need of an option on a row of its own: its name, then what the machine has and its state where
// met, or its state and what to do where missing, the words broken under them where they run long.
func (c checklist) needs(o menu.Option, width int) []string {
	var rows []string
	names, has := c.widths()
	// Draw every need on a row of its own
	for _, n := range o.Needs {
		row := "    " + pad(n.Name, names) + needGap
		// Keep a met need on one row, what the machine has before its state
		if n.Met {
			rows = append(rows, cut(row+dim.Render(pad(n.Says, has))+needGap+stateView(met(n)), width))
			continue
		}
		lead := stateView(status.Missing) + " · "
		hang := ansi.StringWidth(row) + ansi.StringWidth(lead)
		says := strings.Split(ansi.Wrap(n.Says, max(width-hang, 1), ""), "\n")
		// Set every further line of what to do under its first
		for j, l := range says {
			// Hang a further line under what to do
			if j > 0 {
				row, lead = strings.Repeat(" ", hang), ""
			}
			rows = append(rows, cut(row+lead+l, width))
		}
	}
	return rows
}

// met is the state of a need the machine meets: installed for a program, ready for anything else.
func met(n need.Need) status.Word {
	// Name a program the machine installs as installed
	if n.Software {
		return status.Installed
	}
	return status.Ready
}

// widths are the width of the longest need's name and of the longest thing the machine has across every option, so the
// words and the states line up below one another.
func (c checklist) widths() (names, has int) {
	// Measure every need of every option
	for _, o := range c.q.Options {
		// Measure every need's name, and what the machine has for a met one
		for _, n := range o.Needs {
			names = max(names, ansi.StringWidth(n.Name))
			// Measure what the machine has for a met need
			if n.Met {
				has = max(has, ansi.StringWidth(n.Says))
			}
		}
	}
	return names, has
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

// Escape steps back.
func (checklist) Escape() outcome {
	return back
}
