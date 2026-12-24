package tui

import (
	_ "embed"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// aseGrid is the ASE mark's grid of dots, a '#' for each dot and a '.' for each gap, kept identical to artwork's
// brand/ase/logo/lettering/grid.txt. The wordmark draws its braille from it.
//
//go:embed ase-grid.txt
var aseGrid string

// wordmark is the ASE mark in braille row by row, each row as wide as the widest.
var wordmark = rowsOf(braille(aseGrid))

// wordmarkWidth is how many columns the wordmark takes on the screen.
var wordmarkWidth = ansi.StringWidth(wordmark[0])

// brailleDots are the bits of a braille cell's dots, by line and then by column within the cell.
var brailleDots = [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

// braille draws a grid of dots in braille, each cell taking two columns and four lines of the grid. A cell without dots
// reads as a space, and each row ends at its last dot.
func braille(grid string) string {
	lines := strings.Split(strings.Trim(grid, "\n"), "\n")
	var rows []string
	// Draw every band of four lines as one row of cells
	for top := 0; top < len(lines); top += 4 {
		var cells []rune
		// Set every dot of the band in its cell
		for y := top; y < min(top+4, len(lines)); y++ {
			// Set each dot of the line, growing the row to reach it
			for x, c := range lines[y] {
				// Grow the row to the dot's cell
				for len(cells) <= x/2 {
					cells = append(cells, 0x2800)
				}
				// Set the cell's bit for a dot
				if c == '#' {
					cells[x/2] |= brailleDots[y-top][x%2]
				}
			}
		}
		// Read a cell without dots as a space
		for i, c := range cells {
			// Swap the blank cell for a space
			if c == 0x2800 {
				cells[i] = ' '
			}
		}
		rows = append(rows, strings.TrimRight(string(cells), " "))
	}
	return strings.Join(rows, "\n")
}

// The brand's colors for the wordmark: the tide of artwork's brand/colors/tokens.json, signal teal through current cyan
// to deep ocean, blended across the columns on a dark screen, and the accent text of brand/style/tokens.json on a
// light one.
var (
	tide     = lipgloss.Blend1D(wordmarkWidth, lipgloss.Color("#4bdfcb"), accentDark, accentLight)
	lightInk = accentLight
)

// painted are the wordmark's rows painted for a light and a dark screen, drawn once as the lettering stays the same.
var painted = map[bool][]string{false: paintRows(false), true: paintRows(true)}

// mastheadGap is the space between the wordmark and what stands beside it.
const mastheadGap = "  "

// mastheadMinHeight and mastheadMinWidth are the smallest screen the wordmark shows on, with room for ten columns
// beside it. A smaller screen names o3s on one line, keeping its rows for the body.
var (
	mastheadMinHeight = 20
	mastheadMinWidth  = wordmarkWidth + len(mastheadGap) + 10
)

// rowsOf splits a lettering into its rows, padded to the widest on the screen so every row's columns line up with the
// colors.
func rowsOf(art string) []string {
	rows := strings.Split(strings.Trim(art, "\n"), "\n")
	width := 0
	// Find the widest row
	for _, r := range rows {
		width = max(width, ansi.StringWidth(r))
	}
	// Pad every row to the widest
	for i, r := range rows {
		rows[i] = r + strings.Repeat(" ", width-ansi.StringWidth(r))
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

// masthead draws the wordmark in bold along the tide, with o3s's version and the home's place dimmed beside its first
// and second rows and the trail beside its third, each cut at its start where it runs wider than the room the screen
// leaves.
func masthead(width int, dark bool, version, place, trail string) string {
	room := roomBeside(width, wordmarkWidth+len(mastheadGap))
	beside := []string{dim.Render(keepEnd(version, room)), dim.Render(keepEnd(place, room)), keepEnd(trail, room)}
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
	for i, r := range []rune(row) {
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
