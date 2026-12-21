package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// lineStyles are how a line draws its prompt, its text, the rest of a suggestion it offers, and its cursor.
type lineStyles struct {
	Prompt, Text, Suggestion, Cursor lipgloss.Style
}

// line is one line of text the user edits: typed or pasted, moved through by character, word and end, completed to a
// suggestion, and drawn hidden for a secret, within the width it is given.
type line struct {
	prompt string
	value  []rune
	// pos is where the cursor stands, before the rune at that index.
	pos int
	// hidden draws every rune as a dot.
	hidden bool
	// suggestions are the values the line completes to, and pick is the one among those that match it.
	suggestions []string
	pick        int
	width       int
	styles      lineStyles
}

// Value is the line as typed.
func (l line) Value() string {
	return string(l.value)
}

// SetValue replaces the line and puts the cursor at its end.
func (l *line) SetValue(s string) {
	l.value = []rune(s)
	l.pos = len(l.value)
}

// SetWidth sets how many cells the line takes after its prompt.
func (l *line) SetWidth(w int) {
	l.width = w
}

// matches are the suggestions that start with the line, whatever their case.
func (l line) matches() []string {
	// Offer nothing for an empty line
	if len(l.value) == 0 {
		return nil
	}
	var out []string
	typed := strings.ToLower(string(l.value))
	// Take every suggestion that goes on from what the line holds
	for _, s := range l.suggestions {
		// Keep a suggestion that goes on past what the line holds
		if strings.HasPrefix(strings.ToLower(s), typed) && len([]rune(s)) > len(l.value) {
			out = append(out, s)
		}
	}
	return out
}

// suggestion is the suggestion the line offers, and empty where none goes on from it.
func (l line) suggestion() string {
	m := l.matches()
	// Offer nothing where no suggestion matches
	if len(m) == 0 {
		return ""
	}
	return m[l.pick%len(m)]
}

// Update follows a key or a paste, editing the line or moving its cursor.
func (l line) Update(msg tea.Msg) line {
	// Follow a paste or a key press
	switch msg := msg.(type) {
	case tea.PasteMsg:
		l.insert(strings.Map(func(r rune) rune {
			// Keep a pasted line on one line
			if r == '\n' || r == '\r' || r == '\t' {
				return ' '
			}
			return r
		}, msg.Content))
	case tea.KeyPressMsg:
		l.key(msg)
	}
	return l
}

// key follows one key press.
func (l *line) key(k tea.KeyPressMsg) {
	// Edit or move by the key's name
	switch k.String() {
	case "left", "ctrl+b":
		l.pos = max(l.pos-1, 0)
	case "right", "ctrl+f":
		l.pos = min(l.pos+1, len(l.value))
	case "alt+left", "ctrl+left", "alt+b":
		l.pos = l.wordStart()
	case "alt+right", "ctrl+right", "alt+f":
		l.pos = l.wordEnd()
	case "home", "ctrl+a":
		l.pos = 0
	case "end", "ctrl+e":
		l.pos = len(l.value)
	case "backspace", "shift+backspace", "ctrl+h":
		l.cut(max(l.pos-1, 0), l.pos)
	case "delete", "ctrl+d":
		l.cut(l.pos, min(l.pos+1, len(l.value)))
	case "alt+backspace", "ctrl+w", "ctrl+backspace":
		l.cut(l.wordStart(), l.pos)
	case "alt+delete", "alt+d", "ctrl+delete":
		l.cut(l.pos, l.wordEnd())
	case "ctrl+u":
		l.cut(0, l.pos)
	case "ctrl+k":
		l.cut(l.pos, len(l.value))
	case "tab":
		// Complete the line to the suggestion it offers
		if s := l.suggestion(); s != "" {
			l.SetValue(s)
		}
	case "down", "ctrl+n":
		l.pick++
	case "up", "ctrl+p":
		l.pick = max(l.pick-1, 0)
	default:
		// Type the text a key carries, leaving keys that carry none
		if k.Text != "" {
			l.insert(k.Text)
		}
	}
}

// insert puts text in at the cursor, without the control characters it carries, and moves the cursor past it.
func (l *line) insert(s string) {
	r := []rune(strings.Map(func(c rune) rune {
		// Leave out a control character, which the line would draw as an escape
		if unicode.IsControl(c) {
			return -1
		}
		return c
	}, s))
	l.value = append(l.value[:l.pos], append(r, l.value[l.pos:]...)...)
	l.pos += len(r)
	l.pick = 0
}

// cut takes the runes from one index up to another out of the line, and leaves the cursor where they began.
func (l *line) cut(from, to int) {
	l.value = append(l.value[:from], l.value[to:]...)
	l.pos = from
	l.pick = 0
}

// wordStart is where the word before the cursor begins, past any space before the cursor.
func (l line) wordStart() int {
	i := l.pos
	// Step back over the spaces before the cursor
	for i > 0 && unicode.IsSpace(l.value[i-1]) {
		i--
	}
	// Step back over the word
	for i > 0 && !unicode.IsSpace(l.value[i-1]) {
		i--
	}
	return i
}

// wordEnd is where the word after the cursor ends, past any space after the cursor.
func (l line) wordEnd() int {
	i := l.pos
	// Step over the spaces after the cursor
	for i < len(l.value) && unicode.IsSpace(l.value[i]) {
		i++
	}
	// Step over the word
	for i < len(l.value) && !unicode.IsSpace(l.value[i]) {
		i++
	}
	return i
}

// shown is how a rune draws: itself, or a dot on a hidden line.
func (l line) shown(r rune) string {
	// Draw a dot for every rune of a hidden line
	if l.hidden {
		return "•"
	}
	return string(r)
}

// View draws the prompt and as much of the line as fits the width, ending at the cursor where the line runs longer,
// with the cursor on the rune it stands before and the rest of the suggestion after the line.
func (l line) View() string {
	width := max(l.width, 1)
	cells := func(from, to int) int {
		n := 0
		// Count the cells of every rune in the range
		for _, r := range l.value[from:to] {
			n += ansi.StringWidth(l.shown(r))
		}
		return n
	}
	offset := 0
	// Bring the cursor into view, a cell kept for it at the end of the line
	for offset < l.pos && cells(offset, l.pos)+1 > width {
		offset++
	}
	end := offset
	// Take as many runes after the first in view as the width holds
	for end < len(l.value) && cells(offset, end+1) <= width {
		end++
	}
	var b strings.Builder
	b.WriteString(l.styles.Prompt.Render(l.prompt))
	// Draw the runes before the cursor
	for _, r := range l.value[offset:l.pos] {
		b.WriteString(l.styles.Text.Render(l.shown(r)))
	}
	used := cells(offset, l.pos) + 1
	rest := []rune(l.suggestion())
	// Draw the cursor over a rune, over the suggestion, or past the end
	switch {
	case l.pos < end:
		b.WriteString(l.styles.Cursor.Render(l.shown(l.value[l.pos])))
		// Draw the runes after the cursor
		for _, r := range l.value[l.pos+1 : end] {
			b.WriteString(l.styles.Text.Render(l.shown(r)))
		}
		used = cells(offset, end)
	case len(rest) > len(l.value):
		tail := ansi.Truncate(string(rest[len(l.value)+1:]), max(width-used, 0), "")
		b.WriteString(l.styles.Cursor.Render(string(rest[len(l.value)])))
		b.WriteString(l.styles.Suggestion.Render(tail))
		used += ansi.StringWidth(tail)
	default:
		b.WriteString(l.styles.Cursor.Render(" "))
	}
	b.WriteString(strings.Repeat(" ", max(width+1-used, 0)))
	return b.String()
}
