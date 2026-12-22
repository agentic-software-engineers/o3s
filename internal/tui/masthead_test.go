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
	golden.RequireEqual(t, masthead(80, fixture.Version, "~/o3s", "firewall / example.com"))
}

// Without color the masthead keeps the wordmark's rows, the version, the place and the trail as plain text.
func TestMastheadReadsAsPlainText(t *testing.T) {
	got := strings.Split(ansi.Strip(masthead(80, fixture.Version, "~/o3s", "firewall")), "\n")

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
	got := strings.Split(ansi.Strip(masthead(24, fixture.Version, "~/projects/example", "firewall / example.com")), "\n")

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
