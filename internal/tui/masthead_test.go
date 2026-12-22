package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// The masthead draws o3s in figlet's small font, colored along the tide, with the version, the place and the trail
// beside its last three rows.
func TestMastheadDrawsTheWordmarkInTheTide(t *testing.T) {
	golden.RequireEqual(t, masthead(80, true, fixture.Version, "~/o3s", "firewall / example.com"))
}

// Without color the masthead keeps the wordmark's rows, the version, the place and the trail as plain text.
func TestMastheadReadsAsPlainText(t *testing.T) {
	got := strings.Split(ansi.Strip(masthead(80, true, fixture.Version, "~/o3s", "firewall")), "\n")

	want := []string{
		"     ____",
		" ___|__ /___  " + fixture.Version,
		`/ _ \|_ (_-<  ~/o3s`,
		`\___/___/__/  firewall`,
	}
	// Require the four rows with the version, the place and the trail beside them
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("masthead rows (-want +got):\n%s", diff)
	}
}

// A version, a place and a trail wider than the room beside the wordmark keep their ends in view.
func TestMastheadKeepsTheEndsOfWhatRunsWide(t *testing.T) {
	got := strings.Split(ansi.Strip(masthead(24, true, fixture.Version, "~/projects/example", "firewall / example.com")), "\n")

	// Require every row inside the screen
	for _, row := range got {
		// Name the first row that runs over
		if ansi.StringWidth(row) > 24 {
			t.Errorf("row %q runs %d columns, want at most 24", row, ansi.StringWidth(row))
		}
	}
	// Require the ends in view
	if !strings.HasSuffix(got[2], "example") || !strings.HasSuffix(got[3], ".com") {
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
