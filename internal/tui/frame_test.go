package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// framed is a frame of the usual size on the fixture's home.
func framed() frame {
	return frame{width: usualWidth, height: usualHeight, dark: true, version: fixture.Version, place: fixture.HomeDir, trail: fixture.Feature}
}

// The frame pins the key hints to the terminal's last line, however few lines the page above them takes.
func TestTheFramePinsTheHintsToTheLastLine(t *testing.T) {
	p := page{title: fixture.FeatureTitle, content: []string{fixture.Feature}, keys: []key.Binding{keyMove, keyBack}}

	lines := strings.Split(stripped(framed().draw(p)), "\n")

	// Require the hints on the last of the terminal's lines
	if len(lines) != usualHeight || lines[usualHeight-1] != "↑/↓ move · esc back" {
		t.Errorf("draw() = %d lines ending in %q, want %d ending in the hints", len(lines), lines[len(lines)-1], usualHeight)
	}
}

// The frame pins hints that break onto several lines to the terminal's last lines, the content's room shrunk by them.
func TestTheFramePinsBrokenHintsToTheLastLines(t *testing.T) {
	f := framed()
	f.width, f.height = 60, 16
	p := page{title: fixture.FeatureTitle, keys: []key.Binding{keyMove, keySwitch, keyPick, keySearch, keySelect, keyBack}}

	lines := strings.Split(stripped(f.draw(p)), "\n")

	// Require the hints on the last two of the terminal's lines, with the gap above them, and the room left for the rest
	if len(lines) != 16 || lines[13] != "" || !strings.HasPrefix(lines[14], "↑/↓ move") || !strings.HasSuffix(lines[15], "esc back") || f.room(p, p.keys) != 16-topLines(60, 16)-headerGap-1-1-2 {
		t.Errorf("draw() = %d lines with room %d:\n%s", len(lines), f.room(p, p.keys), strings.Join(lines, "\n"))
	}
}

// Content that fills the room the frame leaves keeps the screen at the terminal's height where the hints break onto
// several lines, so the header stays in view.
func TestTheFrameFitsFullContentAboveBrokenHints(t *testing.T) {
	f := framed()
	f.width, f.height = 60, 16
	p := page{title: fixture.FeatureTitle, keys: []key.Binding{keyMove, keySwitch, keyPick, keySearch, keySelect, keyBack}}
	p.content = slices.Repeat([]string{fixture.Feature}, f.room(p, p.keys))

	lines := strings.Split(stripped(f.draw(p)), "\n")

	// Require the terminal's height, the header on top and the hints at the bottom
	if len(lines) != 16 || !strings.HasPrefix(lines[0], "o3s") || !strings.HasSuffix(lines[15], "esc back") {
		t.Errorf("draw() = %d lines:\n%s", len(lines), strings.Join(lines, "\n"))
	}
}

// The frame keeps to the terminal's height with content past the room, the header on top and the hints at the bottom.
func TestTheFrameKeepsToTheTerminalsHeight(t *testing.T) {
	f := framed()
	f.width, f.height = 60, 16
	p := page{title: fixture.FeatureTitle, keys: []key.Binding{keyMove, keySwitch, keyPick, keySearch, keySelect, keyBack}}
	p.content = slices.Repeat([]string{fixture.Feature}, f.room(p, p.keys)+3)

	lines := strings.Split(stripped(f.draw(p)), "\n")

	// Require the terminal's height, the header on top and the hints at the bottom
	if len(lines) != 16 || !strings.HasPrefix(lines[0], "o3s") || !strings.HasSuffix(lines[15], "esc back") {
		t.Errorf("draw() = %d lines:\n%s", len(lines), strings.Join(lines, "\n"))
	}
}

// The frame draws a page's slots top to bottom: the header, the title, the description and the content.
func TestTheFrameDrawsTheSlotsInOrder(t *testing.T) {
	p := page{title: fixture.FeatureTitle, description: fixture.FeatureAbout, content: []string{fixture.OtherFeature}, keys: []key.Binding{keyBack}}

	lines := besideWordmark(strings.Split(stripped(framed().draw(p)), "\n"))

	at := []int{slices.Index(lines, fixture.HomeDir), slices.Index(lines, fixture.FeatureTitle), slices.Index(lines, fixture.FeatureAbout), slices.Index(lines, fixture.OtherFeature)}
	// Require every slot after the one above it
	if !slices.IsSorted(at) || at[0] < 0 {
		t.Errorf("draw() puts the place, title, description and content at lines %v, want them in order:\n%s", at, strings.Join(lines, "\n"))
	}
}

// The frame sets the content apart from a description by an empty line, and draws it right under a title alone.
func TestTheFrameSetsTheContentApartFromADescription(t *testing.T) {
	described := page{title: fixture.FeatureTitle, description: fixture.FeatureAbout, content: []string{fixture.OtherFeature}}
	plain := page{title: fixture.FeatureTitle, content: []string{fixture.OtherFeature}}

	got := []string{stripped(framed().draw(described)), stripped(framed().draw(plain))}

	// Require the gap below a description alone
	if !strings.Contains(got[0], fixture.FeatureAbout+"\n\n"+fixture.OtherFeature) || !strings.Contains(got[1], fixture.FeatureTitle+"\n"+fixture.OtherFeature) {
		t.Errorf("draw() =\n%s\n\nand\n%s", got[0], got[1])
	}
}

// The frame breaks a row of tabs that runs past the width onto further lines, as it breaks the hints, and keeps a row
// that fits on the title's line.
func TestTheFrameBreaksTabsPastTheWidth(t *testing.T) {
	tabs := []string{"Home", "Hosts", "Secrets", "Tools", "Projects", "Activity"}
	p := page{title: fixture.FeatureTitle, tabs: tabs}
	narrow := framed()
	narrow.width = 60

	wide, broken := framed().heading(p), narrow.heading(p)

	joined := stripped(strings.Join(broken, "\n"))
	// Require one line at the usual width, and at the narrow one every tab whole on lines within the width
	if len(wide) != 1 || len(broken) != 2 || ansi.StringWidth(stripped(broken[0])) > 60 || ansi.StringWidth(stripped(broken[1])) > 60 || !containsAll(joined, tabs) {
		t.Errorf("heading() = %q at %d and %q at 60, want one line and two", wide, usualWidth, broken)
	}
}

// containsAll reports whether the text holds every word whole.
func containsAll(text string, words []string) bool {
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, " "+w+" ") })
}

// The frame leaves the content the lines between the heading and the hints, the header, the gaps and the hints taken.
func TestTheFrameLeavesTheContentTheRoomBelowTheHeading(t *testing.T) {
	p := page{title: fixture.FeatureTitle, description: fixture.FeatureAbout}

	room := framed().room(p, p.keys)

	// Require the lines the header, the gap, the title, the description, its gap, the gap and the hints leave
	if want := usualHeight - len(wordmark) - 1 - 1 - 1 - 1 - 2; room != want {
		t.Errorf("room() = %d, want %d", room, want)
	}
}

// A list needs search from the first row past the room the smallest screen leaves below a title and a one-line
// description.
func TestAListNeedsSearchPastTheSmallestScreen(t *testing.T) {
	p := page{title: fixture.FeatureTitle, description: fixture.FeatureAbout}

	room := frame{width: 60, height: 16}.room(p, p.keys)

	// Require search from the row past the room
	if room+1 != searchRows {
		t.Errorf("room() = %d on the smallest screen, want search from row %d", room, room+1)
	}
}
