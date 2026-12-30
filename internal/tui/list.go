package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// searchRows is the fewest rows a list offers search at. The smallest screen, 60 by 16, holds eight rows below the
// two-line header, a title and a one-line description, so a list starts to scroll and needs search at the ninth.
const searchRows = 9

// list is the options, the filter, the cursor and the marks that a choice, a multi-select and a view's tab share.
type list struct {
	options []menu.Option
	// header labels the rows' label and each of their columns.
	header   []string
	filter   string
	cursor   int
	numbered bool
	// marks are the options marked, and nil for a list that takes one.
	marks map[string]bool
	// before are the options as they stood when the user picked the row under the cursor up, and nil while every row
	// rests in place.
	before []menu.Option
	// top is the first row in view, which stays until the cursor leaves the window.
	top int
}

// pick takes the row under the cursor up, so the arrows move it.
func (l *list) pick() {
	l.before = l.options
	l.options = slices.Clone(l.options)
}

// shift moves the row the user holds by the steps given, and keeps it at either end.
func (l *list) shift(by int) {
	j := l.cursor + by
	// Keep a row at either end where it is
	if j < 0 || j >= len(l.options) {
		return
	}
	l.options[l.cursor], l.options[j] = l.options[j], l.options[l.cursor]
	l.cursor = j
}

// drop leaves the row the user holds where it is now.
func (l *list) drop() {
	l.before = nil
}

// putBack returns the row the user holds to where it was.
func (l *list) putBack() {
	o, _ := l.highlighted()
	l.options, l.before = l.before, nil
	l.cursor = max(slices.IndexFunc(l.options, func(p menu.Option) bool { return p.Value == o.Value }), 0)
}

// searchable reports whether the list holds enough rows to need search.
func (l list) searchable() bool {
	return len(l.options) >= searchRows
}

// shown lists the options the filter keeps, in their order.
func (l list) shown() []menu.Option {
	var out []menu.Option
	// Keep every option that matches
	for _, o := range l.options {
		// Take an option whose label or value contains the filter
		if containsFold(o.Shown(), l.filter) || containsFold(o.Value, l.filter) {
			out = append(out, o)
		}
	}
	return out
}

// move follows the keys that move the cursor and edit the filter, typed characters going into the filter where typing
// filters.
func (l *list) move(key, text string, typing bool) {
	n := len(l.shown())
	// Follow the key the user pressed
	switch key {
	case "up":
		l.cursor = max(l.cursor-1, 0)
	case "down":
		l.cursor = min(l.cursor+1, max(n-1, 0))
	case "backspace":
		// Drop the last character of the filter
		if r := []rune(l.filter); typing && len(r) > 0 {
			l.filter, l.cursor = string(r[:len(r)-1]), 0
		}
	default:
		// Take a typed character into the filter
		if typing && text != "" && text != " " {
			l.filter, l.cursor = l.filter+text, 0
		}
	}
}

// highlighted hands back the option under the cursor, and whether there is one.
func (l list) highlighted() (menu.Option, bool) {
	shown := l.shown()
	// Report an empty list
	if l.cursor >= len(shown) {
		return menu.Option{}, false
	}
	return shown[l.cursor], true
}

// picked hands back the option a digit numbers, and whether it numbers one.
func (l list) picked(text string) (menu.Option, bool) {
	shown := l.shown()
	// Read the digit as the number of an option
	if !l.numbered || len(text) != 1 || text[0] < '1' || text[0] > '9' {
		return menu.Option{}, false
	}
	i := int(text[0] - '1')
	// Report a digit beyond the options
	if i >= len(shown) {
		return menu.Option{}, false
	}
	return shown[i], true
}

// toggle marks or unmarks the highlighted option.
func (l *list) toggle() {
	o, ok := l.highlighted()
	// Leave an empty list as it is
	if !ok {
		return
	}
	marks := make(map[string]bool, len(l.marks)+1)
	maps.Copy(marks, l.marks)
	marks[o.Value] = !marks[o.Value]
	l.marks = marks
}

// marked hands back the marked options in their order.
func (l list) marked() []string {
	var out []string
	// Take every marked option in order
	for _, o := range l.options {
		// Take an option the user marked
		if l.marks[o.Value] {
			out = append(out, o.Value)
		}
	}
	return out
}

// view draws the options in the window, each on a line cut to the width with its columns lined up, the line that says
// what the highlighted one is below it, and the line that counts the ones above and below, within the height given.
//
// Where the height runs short, the rows keep their room first, then the count of the rest, the column labels and the
// line that says what the highlighted one is.
func (l list) view(width, height int) []string {
	shown := l.shown()
	// Name a filter that misses every option
	if len(shown) == 0 {
		return []string{dim.Render("  No match for \"" + l.filter + "\"")}
	}
	label, columns := l.fitted(shown, width)
	w := l.window(height)
	var lines []string
	// Label the columns above the rows
	if w.header {
		lines = append(lines, cut(dim.Render(l.heading(l.headed(shown), label, columns)), width))
	}
	// Draw the options in the window
	for i := w.start; i < min(w.start+w.fit, len(shown)); i++ {
		lines = append(lines, l.row(shown[i], i, i == l.cursor, w.detail, label, columns, width)...)
	}
	// Count the options above and below the window where a line is left for them
	if counts := beyond(w.start, len(shown)-w.start-w.fit); counts != "" && len(lines) < height {
		lines = append(lines, dim.Render("  "+counts))
	}
	return lines
}

// window is the part of a list in view: its first row, how many rows fit, and whether the column labels and the line
// that says what the highlighted option is show.
type window struct {
	start, fit     int
	header, detail bool
}

// window fits the rows and the line that counts the rest into the height, leaving out the detail, then the labels,
// and keeps the first row in view until the cursor leaves the window.
func (l list) window(height int) window {
	shown := l.shown()
	w := window{fit: len(shown), header: len(l.headed(shown)) > 0, detail: slices.ContainsFunc(shown, func(o menu.Option) bool { return o.Detail != "" })}
	// Make room for the line that counts the rest where the rows run past the height
	if w.fit+lineOf(w.header)+lineOf(w.detail) > height {
		w.fit = height - 1 - lineOf(w.header) - lineOf(w.detail)
		// Leave out the line that says what the highlighted option is where the rows lack room
		if w.fit < 1 && w.detail {
			w.detail = false
			w.fit++
		}
		// Leave out the column labels where the rows still lack room
		if w.fit < 1 && w.header {
			w.header = false
			w.fit++
		}
		w.fit = max(w.fit, 1)
	}
	// Keep the first row until the cursor leaves the window, and the window within the rows the filter keeps
	w.start = max(min(l.top, l.cursor, len(shown)-w.fit), l.cursor-w.fit+1, 0)
	return w
}

// rowAt is the row of the shown options that a line of the list's view draws, within the height given, and whether the
// line draws one. The detail below the highlighted row belongs to that row.
func (l list) rowAt(line, height int) (int, bool) {
	shown := l.shown()
	w := l.window(height)
	line -= lineOf(w.header)
	// Walk the rows in the window down to the line
	for i := w.start; i < min(w.start+w.fit, len(shown)) && line >= 0; i++ {
		taken := 1 + lineOf(i == l.cursor && w.detail && shown[i].Detail != "")
		// Take the row the line falls on
		if line < taken {
			return i, true
		}
		line -= taken
	}
	return 0, false
}

// clicked moves the cursor to the row a line of the list's view draws, within the height given, and reports whether
// the line draws one.
func (l *list) clicked(line, height int) bool {
	i, ok := l.rowAt(line, height)
	// Leave the cursor where the click missed every row
	if ok {
		l.cursor = i
	}
	return ok
}

// settle keeps the window where view draws it, so the next key moves the cursor within it.
func (l *list) settle(height int) {
	l.top = l.window(height).start
}

// beyond counts the options above and below the window, and is empty where every option is in view.
func beyond(above, below int) string {
	var parts []string
	// Count the options above the window
	if above > 0 {
		parts = append(parts, fmt.Sprintf("↑ %d more", above))
	}
	// Count the options below the window
	if below > 0 {
		parts = append(parts, fmt.Sprintf("↓ %d more", below))
	}
	return strings.Join(parts, " · ")
}

// lineOf is the line a part of a list takes where it shows, and none where it stays out.
func lineOf(shows bool) int {
	// Count a line for a part that shows
	if shows {
		return 1
	}
	return 0
}

// badged is how an option shows in a list, its badge and its tag beside its label.
func badged(o menu.Option) string {
	return o.Shown() + badge(o.Badge) + tag(o.Tag)
}

// tag is an option's state as a dim word beside its label, and empty for an option without one.
func tag(text string) string {
	// Leave out an absent tag
	if text == "" {
		return ""
	}
	return "  " + dim.Render(text)
}

// row draws one option: the pointer where the cursor is, its number, its mark, its label, badge and tag and columns
// lined up, and directly under the highlighted option its detail where the list shows it.
func (l list) row(o menu.Option, i int, current, detailed bool, label int, columns []int, width int) []string {
	var b strings.Builder
	b.WriteString(l.lead(o, i, current))
	b.WriteString(fitTo(badged(o), label))
	// Line every column up with the same column of the other rows
	for c, col := range o.Columns {
		b.WriteString("   ")
		b.WriteString(fitTo(cellView(col), columns[c]))
	}
	lines := []string{cut(strings.TrimRight(b.String(), " "), width)}
	// Say below the highlighted option what it is
	if current && detailed && o.Detail != "" {
		indent := strings.Repeat(" ", ansi.StringWidth(l.lead(o, i, false))+detailInset)
		lines = append(lines, cut(indent+dim.Render(o.Detail), width))
	}
	return lines
}

// detailInset sets the detail under a row in from the row's label.
const detailInset = 2

// lead is what a row draws before its label: the pointer where the cursor is, its number where a digit picks it, and
// its mark where the user may mark it.
func (l list) lead(o menu.Option, i int, current bool) string {
	var b strings.Builder
	b.WriteString("  ")
	// Point at the highlighted option, as held where the user carries it
	switch {
	case current && l.before != nil:
		b.Reset()
		b.WriteString(pointer.Render("↕ "))
	case current:
		b.Reset()
		b.WriteString(pointer.Render("❯ "))
	}
	// Number an option a digit picks, and keep the room of the number beside one past the digits
	switch {
	case l.numbered && i < 9:
		fmt.Fprintf(&b, "%d. ", i+1)
	case l.numbered:
		b.WriteString("   ")
	}
	// Show the mark of an option the user may mark
	if l.marks != nil {
		box := "[ ] "
		// Fill the box of a marked option
		if l.marks[o.Value] {
			box = marked.Render("[x]") + " "
		}
		b.WriteString(box)
	}
	return b.String()
}

// leads is the widest lead the rows draw.
func (l list) leads(options []menu.Option) int {
	widest := 0
	// Measure the lead of every row
	for i, o := range options {
		widest = max(widest, ansi.StringWidth(l.lead(o, i, false)))
	}
	return widest
}

// headed are the labels of the label and of the columns the rows hold, so a column no row fills shows no label, and
// none where no row holds a column.
func (l list) headed(options []menu.Option) []string {
	held := 0
	// Count the columns of the row that holds the most
	for _, o := range options {
		held = max(held, len(o.Columns))
	}
	// Label nothing above rows without a column, such as an action alone
	if held == 0 {
		return nil
	}
	return l.header[:min(len(l.header), held+1)]
}

// heading lines the header up with the rows below it, past the room their pointer, number and mark take.
func (l list) heading(header []string, label int, columns []int) string {
	var b strings.Builder
	b.WriteString("  ")
	// Leave the room a number takes
	if l.numbered {
		b.WriteString("   ")
	}
	// Leave the room a mark takes
	if l.marks != nil {
		b.WriteString("    ")
	}
	b.WriteString(fitTo(header[0], label))
	// Line every column's label up with its column
	for c, h := range header[1:] {
		b.WriteString("   ")
		// Fit a label to a column the rows hold
		if c < len(columns) {
			h = fitTo(h, columns[c])
		}
		b.WriteString(h)
	}
	return strings.TrimRight(b.String(), " ")
}

// fitted are the widths of the label and the columns, the columns without a state shortened from the last one on and
// the label after them until a row fits the width, so every state stays whole and the label longest.
func (l list) fitted(options []menu.Option, width int) (int, []int) {
	label, columns := widths(options, l.headed(options))
	over := l.leads(options) + label - width
	shorter := []*int{&label}
	// Count every column in, and let the ones without a state shorten
	for c := range columns {
		over += len(columnGap) + columns[c]
		// Keep a column with a state whole
		if !slices.ContainsFunc(options, func(o menu.Option) bool { return c < len(o.Columns) && o.Columns[c].State != "" }) {
			shorter = append(shorter, &columns[c])
		}
	}
	// Shorten the last part that may shorten first, where the width is known
	for _, part := range slices.Backward(shorter) {
		// Stop once the row fits
		if width <= 0 || over <= 0 {
			break
		}
		by := min(over, max(*part-minPart, 0))
		*part -= by
		over -= by
	}
	return label, columns
}

// columnGap sets the columns of a row apart.
const columnGap = "   "

// minPart is the fewest cells a label or a column shortens to, a character and the ellipsis.
const minPart = 2

// fitTo cuts a value to a width with an ellipsis and fills it with spaces to the width.
func fitTo(v string, width int) string {
	return pad(cut(v, width), width)
}

// widths measures the widest label and the widest value of each column across options and the header's labels.
func widths(options []menu.Option, header []string) (int, []int) {
	label := 0
	var columns []int
	// Count the header's labels in
	if len(header) > 0 {
		label = ansi.StringWidth(header[0])
		// Measure every column's label
		for _, h := range header[1:] {
			columns = append(columns, ansi.StringWidth(h))
		}
	}
	// Measure every option
	for _, o := range options {
		label = max(label, ansi.StringWidth(badged(o)))
		// Measure every column of the option
		for c, col := range o.Columns {
			// Grow the columns to the number this option has
			for len(columns) <= c {
				columns = append(columns, 0)
			}
			columns[c] = max(columns[c], ansi.StringWidth(cellView(col)))
		}
	}
	return label, columns
}

// pad fills a value with spaces to a width.
func pad(v string, width int) string {
	return v + strings.Repeat(" ", max(width-ansi.StringWidth(v), 0))
}

// cut shortens a line to a width, ending it in an ellipsis where it runs longer.
func cut(line string, width int) string {
	// Keep a line whole where the screen's width is still unset or the line fits
	if width <= 0 || ansi.StringWidth(line) <= width {
		return line
	}
	return ansi.Truncate(line, width, "…")
}

// containsFold reports whether a value contains a filter, ignoring case.
func containsFold(value, filter string) bool {
	return strings.Contains(strings.ToLower(value), strings.ToLower(filter))
}
