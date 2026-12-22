package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// wordmark is o3s in figlet's small font, as figlet -f small o3s writes it with the font's own file, small.flf.
var wordmark = [...]string{
	"     ____   ",
	" ___|__ /___",
	`/ _ \|_ (_-<`,
	`\___/___/__/`,
}

// tide is the brand's gradient, signal teal through current cyan to deep ocean, blended across the wordmark's columns.
var tide = lipgloss.Blend1D(len(wordmark[0]), lipgloss.Color("#4bdfcb"), lipgloss.Color("#27bbe5"), lipgloss.Color("#3b6fe0"))

// mastheadGap is the space between the wordmark and what stands beside it.
const mastheadGap = "  "

// mastheadMinHeight is the shortest screen the wordmark shows on. A shorter screen names o3s on one line, keeping its
// rows for the body.
const mastheadMinHeight = 20

// screenTop draws the top of the screen: the masthead where the screen is tall enough for it, and a header of two lines
// on a short one.
func screenTop(width, height int, version, place, trail string) string {
	// Keep the rows of a short screen for the body
	if short(height) {
		return header(width, version, place, trail)
	}
	return masthead(width, version, place, trail)
}

// topLines is how many lines the top of a screen of the height takes.
func topLines(height int) int {
	// Count the header's two lines on a short screen
	if short(height) {
		return 2
	}
	return len(wordmark)
}

// short reports whether a screen of the height is too short for the wordmark, a height yet to be known counting as
// tall.
func short(height int) bool {
	return height > 0 && height < mastheadMinHeight
}

// header names o3s in bold with its version and the home's place dimmed on one line, and the trail on the next.
func header(width int, version, place, trail string) string {
	lead := "o3s" + mastheadGap + version + mastheadGap
	return title.Render("o3s") + mastheadGap + dim.Render(version) + mastheadGap + dim.Render(keepEnd(place, width-ansi.StringWidth(lead))) + "\n" + keepEnd(trail, width)
}

// masthead draws the wordmark in bold along the tide, with o3s's version and the home's place dimmed beside its second
// and third rows and the trail beside its fourth, each cut at its start where it runs wider than the room the screen
// leaves.
func masthead(width int, version, place, trail string) string {
	room := width - len(wordmark[0]) - len(mastheadGap)
	beside := []string{"", dim.Render(keepEnd(version, room)), dim.Render(keepEnd(place, room)), keepEnd(trail, room)}
	rows := make([]string, len(wordmark))
	// Draw every row of the wordmark with what stands beside it
	for i, row := range wordmark {
		rows[i] = paint(row)
		// Set the version, the place or the trail beside the row that carries one
		if beside[i] != "" {
			rows[i] += mastheadGap + beside[i]
			continue
		}
		rows[i] = strings.TrimRight(rows[i], " ")
	}
	return strings.Join(rows, "\n")
}

// paint draws one row of the wordmark in bold, each column in its own color of the tide.
func paint(row string) string {
	var b strings.Builder
	// Color every character by its column, leaving spaces plain
	for i, r := range row {
		// Keep a space plain, so the row's end trims
		if r == ' ' {
			b.WriteRune(r)
			continue
		}
		b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(tideAt(i)).Render(string(r)))
	}
	return b.String()
}

// tideAt is the tide's color at a column of the wordmark.
func tideAt(column int) color.Color {
	return tide[min(column, len(tide)-1)]
}

// keepEnd cuts text at its start where it runs wider than the room, so its end stays in view.
func keepEnd(text string, room int) string {
	over := ansi.StringWidth(text) - room
	// Keep text that fits, and text on a screen too narrow to measure
	if room <= 0 || over <= 0 {
		return text
	}
	return ansi.TruncateLeft(text, over+1, "…")
}
