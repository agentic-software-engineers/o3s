package tui

import (
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/status"
)

// nonBreakingHyphen holds a hyphenated word together while its line breaks, and nonBreakingSpace two words.
const (
	nonBreakingHyphen = "\u2011"
	nonBreakingSpace  = "\u00a0"
)

// pane holds the output of a dialog's commands, drawn in the room the screen gives it at each frame, broken at words
// to its width and scrolled to its end as it grows.
type pane struct {
	lines []string
	// top is the first line in view once the user scrolled away from the end, which the pane follows otherwise.
	top      int
	scrolled bool
}

// add appends a line and keeps the end in view.
func (p *pane) add(line string) {
	p.lines = append(p.lines, Colored(line))
	p.scrolled = false
}

// redraw puts a line in the place of the last one, as a progress bar redraws itself.
func (p *pane) redraw(line string) {
	// Add the line where the pane is still empty
	if len(p.lines) == 0 {
		p.add(line)
		return
	}
	p.lines[len(p.lines)-1] = Colored(line)
	p.scrolled = false
}

// in is the pane laid out in the room given: every line broken at its words to the width, at the line the user
// scrolled to or at the end.
func (p pane) in(width, height int) viewport.Model {
	shown := make([]string, 0, len(p.lines))
	// Fit every line to the width
	for _, line := range p.lines {
		shown = append(shown, wrapped(line, width)...)
	}
	v := viewport.New(viewport.WithWidth(width), viewport.WithHeight(max(height, minPaneLines)))
	v.SetContentLines(shown)
	v.GotoBottom()
	// Stay at the line the user scrolled to
	if p.scrolled {
		v.SetYOffset(p.top)
	}
	return v
}

// scroll follows the keys that page through long output in the room given, and keeps following the end once the
// user is back at it.
func (p *pane) scroll(msg tea.Msg, width, height int) {
	v, _ := p.in(width, height).Update(msg)
	p.top, p.scrolled = v.YOffset(), !v.AtBottom()
}

// overflows reports whether the output runs longer than the room given.
func (p pane) overflows(width, height int) bool {
	v := p.in(width, height)
	return v.TotalLineCount() > v.Height()
}

// View draws the lines in reach of the room given.
func (p pane) View(width, height int) string {
	return p.in(width, height).View()
}

// wrapped breaks a line at its words to a width, going on under a listed item, and keeps it whole while the width is
// still unset.
func wrapped(line string, width int) []string {
	hang := hangOf(ansi.Strip(line))
	room := width - hang
	// Keep a line whole where the screen lacks room
	if width <= 0 || room <= 0 {
		return []string{line}
	}
	// Hold every word together across its hyphens, so a command reads as written
	held := strings.ReplaceAll(line, "-", nonBreakingHyphen)
	broken := ansi.Wrap(held, room, "")
	// Break a word too long for any line where it stands, so its item starts on the first line
	if longestWord(ansi.Strip(line)) > room {
		broken = ansi.Hardwrap(held, room, true)
	}
	lines := strings.Split(strings.NewReplacer(nonBreakingHyphen, "-", nonBreakingSpace, " ").Replace(broken), "\n")
	// Set every further line under the item it belongs to
	for i := 1; i < len(lines); i++ {
		lines[i] = strings.Repeat(" ", hang) + strings.TrimLeft(lines[i], " ")
	}
	return lines
}

// hangOf measures how far a line's further lines sit in: under the text of a listed item, and under its indent otherwise.
func hangOf(line string) int {
	text := strings.TrimLeft(line, " ")
	hang := len(line) - len(text)
	// Sit under the text that follows an item's sign
	for _, sign := range []string{"+ ", "- ", "~ "} {
		// Take the sign the item starts with
		if strings.HasPrefix(text, sign) {
			return hang + len(sign)
		}
	}
	return hang
}

// longestWord measures the widest word of a line.
func longestWord(line string) int {
	widest := 0
	// Measure every word
	for word := range strings.FieldsSeq(line) {
		widest = max(widest, ansi.StringWidth(word))
	}
	return widest
}

// Colored marks the lines that add, remove, change, warn or fail with the theme's colors, an error in the color of
// a failed run.
func Colored(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	// Color a line by the sign it starts with
	switch {
	case strings.HasPrefix(trimmed, "error:"):
		return looks[status.Failed].color.Render(line)
	case strings.HasPrefix(trimmed, "warning:"):
		return warning.Render(line)
	case strings.HasPrefix(trimmed, "+ "):
		return added.Render(line)
	case strings.HasPrefix(trimmed, "- "):
		return removed.Render(line)
	}
	return line
}
