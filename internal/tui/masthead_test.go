package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// Every dot of a cell of the grid sets the braille dot at the same place in the cell.
func TestBrailleSetsTheDotAtEachPlaceOfACell(t *testing.T) {
	grids := map[string]string{
		"#.\n..\n..\n..": "⠁", ".#\n..\n..\n..": "⠈",
		"..\n#.\n..\n..": "⠂", "..\n.#\n..\n..": "⠐",
		"..\n..\n#.\n..": "⠄", "..\n..\n.#\n..": "⠠",
		"..\n..\n..\n#.": "⡀", "..\n..\n..\n.#": "⢀",
	}
	// Draw every grid of one dot
	for grid, want := range grids {
		got := braille(grid)

		// Require the dot at the same place
		if got != want {
			t.Errorf("braille(%q) = %q, want %q", grid, got, want)
		}
	}
}

// A cell of the grid without dots reads as a space, and each row ends at its last dot.
func TestBrailleLeavesEmptyCellsAsSpaces(t *testing.T) {
	got := braille("..##..\n......\n......\n......\n......\n......\n....##\n......")

	// Require the space before the dots and no space after them
	if want := " ⠉\n  ⠤"; got != want {
		t.Errorf("braille = %q, want %q", got, want)
	}
}

// The wordmark is the ASE mark, drawn in braille from its grid of dots.
func TestTheWordmarkIsTheMarkInBraille(t *testing.T) {
	golden.RequireEqual(t, strings.Join(wordmark, "\n"))
}

// rowsOf pads every row to the widest by the columns its characters take on the screen.
func TestRowsOfPadsByColumns(t *testing.T) {
	got := rowsOf("⣿\n⣿⣿")

	// Require the short row padded to two columns
	if diff := cmp.Diff([]string{"⣿ ", "⣿⣿"}, got); diff != "" {
		t.Errorf("rowsOf (-want +got):\n%s", diff)
	}
}

// paint colors every character by the column it stands at, each braille cell taking the next color of the tide.
func TestPaintColorsEveryCellByItsColumn(t *testing.T) {
	ink := func(column int) string {
		return lipgloss.NewStyle().Bold(true).Foreground(inkAt(column, true)).Render("⣿")
	}

	got := paint("⣿ ⣿", true)

	// Require the third column in the tide's third color
	if want := ink(0) + " " + ink(2); got != want {
		t.Errorf("paint = %q, want %q", got, want)
	}
}

// The masthead draws the ASE mark, colored along the tide, with the version, the place and the trail beside its three
// rows.
func TestMastheadDrawsTheWordmarkInTheTide(t *testing.T) {
	golden.RequireEqual(t, masthead(80, true, fixture.Version, "~/o3s", "firewall / example.com"))
}

// Without color the masthead keeps the wordmark's rows, the version, the place and the trail as plain text.
func TestMastheadReadsAsPlainText(t *testing.T) {
	got := strings.Split(ansi.Strip(masthead(80, true, fixture.Version, "~/o3s", "firewall")), "\n")

	want := []string{
		wordmark[0] + mastheadGap + fixture.Version,
		wordmark[1] + mastheadGap + "~/o3s",
		wordmark[2] + mastheadGap + "firewall",
	}
	// Require the three rows with the version, the place and the trail beside them
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("masthead rows (-want +got):\n%s", diff)
	}
}

// A version, a place and a trail wider than the room beside the wordmark keep their ends in view.
func TestMastheadKeepsTheEndsOfWhatRunsWide(t *testing.T) {
	got := strings.Split(ansi.Strip(masthead(mastheadMinWidth, true, fixture.Version, "~/projects/example", "firewall / example.com")), "\n")

	// Require every row inside the screen
	for _, row := range got {
		// Name the first row that runs over
		if ansi.StringWidth(row) > mastheadMinWidth {
			t.Errorf("row %q runs %d columns, want at most %d", row, ansi.StringWidth(row), mastheadMinWidth)
		}
	}
	// Require the ends in view
	if !strings.HasSuffix(got[1], "example") || !strings.HasSuffix(got[2], ".com") {
		t.Errorf("masthead rows = %q, want the place and the trail to keep their ends", got)
	}
}

// On a light screen the wordmark takes the accent text in place of the tide, whose start reads faint on white.
func TestMastheadTakesTheAccentTextOnALightScreen(t *testing.T) {
	golden.RequireEqual(t, masthead(80, false, fixture.Version, "~/o3s", "firewall"))
}

// A screen too narrow or too short for the wordmark names o3s on one line, with the trail below.
func TestScreenTopNamesO3sOnOneLineOnASmallScreen(t *testing.T) {
	sizes := map[string][2]int{"narrow": {mastheadMinWidth - 1, mastheadMinHeight}, "short": {mastheadMinWidth, mastheadMinHeight - 1}}
	// Draw the top of every small screen
	for name, size := range sizes {
		t.Run(name, func(t *testing.T) {
			got := strings.Split(ansi.Strip(screenTop(size[0], size[1], true, fixture.Version, "~/o3s", "firewall")), "\n")

			// Require the two lines of the header, each within the screen
			if len(got) != topLines(size[0], size[1]) || !strings.HasPrefix(got[0], "o3s  "+fixture.Version) || got[1] != "firewall" {
				t.Errorf("screenTop(%v) = %q, want o3s with its version and the trail below", size, got)
			}
			// Require every line within the screen's width
			for _, line := range got {
				// Name the first line that runs over
				if ansi.StringWidth(line) > size[0] {
					t.Errorf("line %q runs %d columns, want at most %d", line, ansi.StringWidth(line), size[0])
				}
			}
		})
	}
}
