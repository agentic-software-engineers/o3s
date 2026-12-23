package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// wordmarkArt is o3s as figlet -f small o3s writes it with the font's own file, small.flf. Another lettering takes its
// place as one string.
const wordmarkArt = `
     ____
 ___|__ /___
/ _ \|_ (_-<
\___/___/__/
`

// wordmark is the lettering row by row, each row as wide as the widest.
var wordmark = rowsOf(wordmarkArt)

// The brand's colors for the wordmark: the tide of artwork's brand/colors/tokens.json, signal teal through current cyan
// to deep ocean, blended across the columns on a dark screen, and the accent text of brand/style/tokens.json on a
// light one.
var (
	tide     = lipgloss.Blend1D(len(wordmark[0]), lipgloss.Color("#4bdfcb"), lipgloss.Color("#27bbe5"), lipgloss.Color("#3b6fe0"))
	lightInk = lipgloss.Color("#3b6fe0")
)

// painted are the wordmark's rows painted for a light and a dark screen, drawn once as the lettering stays the same.
var painted = map[bool][]string{false: paintRows(false), true: paintRows(true)}

// mastheadGap is the space between the wordmark and what stands beside it.
const mastheadGap = "  "

// mastheadMinHeight and mastheadMinWidth are the smallest screen the wordmark shows on, with room for ten columns
// beside it. A smaller screen names o3s on one line, keeping its rows for the body.
const (
	mastheadMinHeight = 20
	mastheadMinWidth  = 24
)

// rowsOf splits a lettering into its rows, padded to the widest so every row's columns line up with the colors.
func rowsOf(art string) []string {
	rows := strings.Split(strings.Trim(art, "\n"), "\n")
	width := 0
	// Find the widest row
	for _, r := range rows {
		width = max(width, len(r))
	}
	// Pad every row to the widest
	for i, r := range rows {
		rows[i] = r + strings.Repeat(" ", width-len(r))
	}
	return rows
}

// screenTop draws the top of the screen: the masthead where the screen is large enough for it, and a header of two
// lines on a small one.
func screenTop(width, height int, dark bool, version, place, trail string) string {
	// Keep the rows of a small screen for the body
	if small(width, height) {
		return header(width, version, place, trail)
	}
	return masthead(width, dark, version, place, trail)
}

// topLines is how many lines the top of a screen of the size takes.
func topLines(width, height int) int {
	// Count the header's two lines on a small screen
	if small(width, height) {
		return 2
	}
	return len(wordmark)
}

// small reports whether a screen of the size is too small for the wordmark, a size yet to be known counting as large.
func small(width, height int) bool {
	return (height > 0 && height < mastheadMinHeight) || (width > 0 && width < mastheadMinWidth)
}

// header names o3s in bold with its version and the home's place dimmed on one line, and the trail on the next.
func header(width int, version, place, trail string) string {
	lead := "o3s" + mastheadGap + version + mastheadGap
	return title.Render("o3s") + mastheadGap + dim.Render(version) + mastheadGap + dim.Render(keepEnd(place, roomBeside(width, ansi.StringWidth(lead)))) + "\n" + keepEnd(trail, width)
}

// masthead draws the wordmark in bold along the tide, with o3s's version and the home's place dimmed beside its second
// and third rows and the trail beside its fourth, each cut at its start where it runs wider than the room the screen
// leaves.
func masthead(width int, dark bool, version, place, trail string) string {
	room := roomBeside(width, len(wordmark[0])+len(mastheadGap))
	beside := []string{"", dim.Render(keepEnd(version, room)), dim.Render(keepEnd(place, room)), keepEnd(trail, room)}
	rows := make([]string, len(wordmark))
	// Draw every row of the wordmark with what stands beside it
	for i := range wordmark {
		rows[i] = painted[dark][i]
		// Set the version, the place or the trail beside the row that carries one
		if beside[i] != "" {
			rows[i] += mastheadGap + beside[i]
			continue
		}
		rows[i] = strings.TrimRight(rows[i], " ")
	}
	return strings.Join(rows, "\n")
}

// paintRows draws every row of the wordmark for a light or a dark screen.
func paintRows(dark bool) []string {
	rows := make([]string, len(wordmark))
	// Paint every row
	for i, row := range wordmark {
		rows[i] = paint(row, dark)
	}
	return rows
}

// paint draws one row of the wordmark in bold, each column in its own color of the tide on a dark screen, and in the
// accent text on a light one.
func paint(row string, dark bool) string {
	var b strings.Builder
	// Color every character by its column, leaving spaces plain
	for i, r := range row {
		// Keep a space plain, so the row's end trims
		if r == ' ' {
			b.WriteRune(r)
			continue
		}
		b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(inkAt(i, dark)).Render(string(r)))
	}
	return b.String()
}

// inkAt is the wordmark's color at a column: the tide's on a dark screen, and the accent text on a light one.
func inkAt(column int, dark bool) color.Color {
	// Keep the accent text on a light screen, where the tide's start reads faint
	if !dark {
		return lightInk
	}
	return tide[min(column, len(tide)-1)]
}

// roomBeside is the room a screen of the width leaves beside the columns a line takes, at least one, and none for a
// width yet to be known.
func roomBeside(width, taken int) int {
	// Leave a width yet to be known unmeasured
	if width <= 0 {
		return 0
	}
	return max(width-taken, 1)
}

// keepEnd cuts text at its start where it runs wider than the room, so its end stays in view.
func keepEnd(text string, room int) string {
	over := ansi.StringWidth(text) - room
	// Keep text that fits, and text on a screen yet to be measured
	if room <= 0 || over <= 0 {
		return text
	}
	return ansi.TruncateLeft(text, over+1, "…")
}
