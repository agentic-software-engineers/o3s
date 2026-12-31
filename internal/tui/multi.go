package tui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// multi takes any number of a question's options, filtered as the user types where the list needs search, and marked
// with Space.
type multi struct {
	q menu.Question
	list
}

// newMulti starts a multi-select with the question's defaults marked.
func newMulti(q menu.Question) multi {
	m := multi{q: q}
	m.options, m.marks = q.Options, map[string]bool{}
	// Mark every default
	for _, d := range q.Default {
		m.marks[d] = true
	}
	return m
}

// Update follows a key or a click: a click marks the option it lands on, typing filters, Space marks, Enter hands back
// the marks, Esc clears the filter or steps back.
func (m multi) Update(msg tea.Msg) (field, result, tea.Cmd) {
	// Mark or unmark the option a click lands on, as Space does the highlighted one
	if click, isClick := msg.(clickMsg); isClick {
		above := tall(m.above(click.width))
		// Keep the marks where the click misses every option
		if !m.clicked(click.line-above, click.height-above) {
			return m, result{}, nil
		}
		msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	}
	k, isKey := msg.(tea.KeyPressMsg)
	// Keep the field as it is on anything but a key
	if !isKey {
		return m, result{}, nil
	}
	// Follow the key the user pressed
	switch k.String() {
	case "esc":
		// Step back where Esc steps back, else clear the filter
		if m.Escape() == back {
			return m, result{outcome: back}, nil
		}
		m.filter, m.cursor = "", 0
	case "enter":
		values := m.marked()
		// Take the highlighted option where the marks are empty
		if o, ok := m.highlighted(); len(values) == 0 && ok {
			values = []string{o.Value}
		}
		// Hand back what the user chose
		if len(values) > 0 {
			return m, result{outcome: answered, values: values}, nil
		}
	case "space":
		m.toggle()
	default:
		m.move(k.String(), k.Text, m.searchable())
	}
	return m, result{}, nil
}

// Head is the multi-select's title and description.
func (m multi) Head() page {
	return heading(m.q)
}

// View draws the filter once typed, and the options with their marks.
func (m multi) View(width, height int) string {
	lines := m.above(width)
	lines = append(lines, m.view(width, height-tall(lines))...)
	return strings.Join(lines, "\n")
}

// Fit keeps the options' window where the user scrolled it, within the room below the lines above them.
func (m multi) Fit(width, height int) field {
	m.settle(height - tall(m.above(width)))
	return m
}

// above draws the filter once typed, the line above the options.
func (m multi) above(_ int) []string {
	var lines []string
	// Show the filter once the user types
	if m.filter != "" {
		lines = append(lines, dim.Render("  ⌕ ")+m.filter)
	}
	return lines
}

// Keys are the keys of a multi-select.
func (m multi) Keys() []key.Binding {
	// Name typing to search where the list takes it
	if m.searchable() {
		return []key.Binding{keyMove, keyToggle, keyType, keySelect, keyBack}
	}
	return []key.Binding{keyMove, keyToggle, keySelect, keyBack}
}

// Escape steps back from an empty filter, and clears any other.
func (m multi) Escape() outcome {
	// Step back where the filter is empty
	if m.filter == "" {
		return back
	}
	return open
}
