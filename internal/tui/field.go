package tui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// outcome is what a key did to a field.
type outcome int

const (
	// open keeps the field asking.
	open outcome = iota
	// answered ends the field with values.
	answered
	// back steps back to the previous question.
	back
	// editRow asks again the question a review's row shows the answer of, which the values name.
	editRow
)

// result is the outcome of a key and the values an answer carries.
type result struct {
	outcome outcome
	values  []string
}

// clickMsg is a click or a tap on a line of a field's view, counted from its first line, on the field drawn within the
// width and the height given.
type clickMsg struct {
	line, width, height int
}

// field asks one question on the screen the app draws.
type field interface {
	// Update follows a message and reports what it did.
	Update(msg tea.Msg) (field, result, tea.Cmd)
	// Head is the question's title, tabs and description, which the frame draws above its content.
	Head() page
	// View draws the question's content and choices within the width and the height the frame leaves them.
	View(width, height int) string
	// Fit keeps the window of rows where the user scrolled it, within the width and the height the field has.
	Fit(width, height int) field
	// Keys are the keys the field takes now, as the hints name them.
	Keys() []key.Binding
	// Escape is what Esc does to the field now, answered without following the key.
	Escape() outcome
}

// newField builds the field that asks a question of its kind, drawn for a dark background or a light one.
func newField(q menu.Question, dark bool) field {
	// Build the field of the question's kind
	switch q.Kind {
	case menu.Multi:
		return newMulti(q)
	case menu.Input, menu.Hidden:
		return newText(q, dark)
	case menu.Confirm:
		return newConfirm(q)
	case menu.View:
		return newView(q)
	case menu.Select:
		return newChoice(q)
	case menu.Checklist:
		return newChecklist(q)
	case menu.Review:
		return newReview(q)
	}
	return newChoice(q)
}

// heading is a question's title and the line that says what it is about, for the frame's slots above its content.
func heading(q menu.Question) page {
	return page{title: q.Title, description: q.About}
}

// tall counts the screen lines the lines above a list's rows take, a line that breaks counting each of its lines, so
// every list draws, fits and takes clicks below the same count.
func tall(lines []string) int {
	// Count nothing above a list without lines above its rows
	if len(lines) == 0 {
		return 0
	}
	return lipgloss.Height(strings.Join(lines, "\n"))
}

// facts draws labeled facts with their values lined up.
func facts(fs []menu.Fact, width int) []string {
	label := 0
	// Measure the longest label
	for _, f := range fs {
		label = max(label, len(f.Label))
	}
	var lines []string
	// Draw every fact
	for _, f := range fs {
		lines = append(lines, cut("  "+dim.Render(pad(f.Label, label))+"   "+cellView(f.Cell()), width))
	}
	return lines
}
