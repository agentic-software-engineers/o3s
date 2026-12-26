package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/menu/menutest"
)

// An option's edit saves at once and lands back on the options view at the option's row.
func TestFlowFeatureOptionEditLandsOnItsRow(t *testing.T) {
	m, ran := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(chosen(t, m, "feature"), keys(enter, enter, down, enter, "1", "a")...)

	// Require the options view again, on the mode
	requireLines(t, m, "Changes apply on the next rebuild.", "❯ "+fixture.Choice+"      "+fixture.OtherChoiceValue+"   "+fixture.ChoiceValue, "    "+fixture.ChoiceAbout)
	// Report anything but one configure run
	if len(*ran) != 1 {
		t.Errorf("ran %v, want one configure", *ran)
	}
}

// Moving a feature and dropping it where it was stays idle, Esc puts a moved one back.
func TestFlowFeatureRowMovesBack(t *testing.T) {
	m, ran := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(chosen(t, m, "feature"), keys("m", down)...)

	// Require the row carried below the other
	requireLines(t, m, "  "+fixture.OtherFeature+"     "+fixture.Major+"     "+fixture.Store+"   none", "↕ "+fixture.Feature+"      "+fixture.Major+"     "+fixture.Store+"   "+fixture.OtherHost)

	m, _ = drive(m, esc)

	// Require the first order back
	requireLines(t, m, "❯ "+fixture.Feature+"      "+fixture.Major+"     "+fixture.Store+"   "+fixture.OtherHost, "  "+fixture.OtherFeature+"     "+fixture.Major+"     "+fixture.Store+"   none")
	// Report a command run for a row put back
	if len(*ran) != 0 {
		t.Errorf("ran %v, want nothing", *ran)
	}
}

// longStore is a store that offers more features than a short terminal shows at once.
type longStore struct{ menutest.Lookup }

// Catalog lists the store's features, each named apart.
func (longStore) Catalog(string) ([]menu.Offer, error) {
	out := make([]menu.Offer, 0, longStoreFeatures)
	// Name every feature by its place
	for i := range longStoreFeatures {
		out = append(out, menu.Offer{ID: fmt.Sprintf("%s-%02d", fixture.Feature, i), Name: fixture.FeatureTitle, Description: fixture.FeatureAbout})
	}
	return out, nil
}

// Peek lists the store's features at once, as a catalog read already.
func (s longStore) Peek(store string) ([]menu.Offer, bool, error) {
	catalog, err := s.Catalog(store)
	return catalog, true, err
}

// longStoreFeatures is how many features the long store offers.
const longStoreFeatures = 20

// The Discover tab keeps every feature in reach on a short terminal: the row under the cursor stays in view all the
// way down, and the screen stays within the terminal.
func TestFlowFeatureDiscoverScrollsOnAShortTerminal(t *testing.T) {
	h := homeNamed(t, "running")
	h.Lookup = longStore{}
	// Check the short sizes the menu runs at
	for _, height := range []int{12, 14, 16} {
		t.Run(strconv.Itoa(height), func(t *testing.T) {
			m, _ := onHome(t, h, usualWidth, height)
			m = chosen(t, m, "feature")
			m = toTab(t, m, m.field.(view), "Discover")

			// Move down through every feature
			for i := range longStoreFeatures {
				shown := screen(m)
				want := fmt.Sprintf("❯ [ ] %s-%02d", fixture.Feature, i)
				// Require the row under the cursor in view, on a screen within the terminal
				if len(shown) > height || !slices.ContainsFunc(shown, func(l string) bool { return strings.HasPrefix(l, want) }) {
					t.Fatalf("row %d: %d lines, want %q within %d:\n%s", i, len(shown), want, height, strings.Join(shown, "\n"))
				}
				m, _ = drive(m, down)
			}
		})
	}
}

// The Discover tab scrolls on a short terminal the same as before, frame by frame: at the top, on the way down, with a
// feature marked and on the way back up, every frame within the rules of a screen.
func TestScreenDiscoverScrolls(t *testing.T) {
	t.Setenv("HOME", fixture.UserHome)
	h := homeNamed(t, "running")
	h.Lookup = longStore{}
	m, _ := onHome(t, h, usualWidth, 14)
	m = chosen(t, m, "feature")
	m = toTab(t, m, m.field.(view), "Discover")
	var b strings.Builder
	// keep writes the frame and requires it within the rules
	keep := func(name string) {
		p, lines := drawnPage(m)
		// Require every frame within the rules of a screen
		if breaks := screenBreaks(m, p, lines); len(breaks) > 0 {
			t.Errorf("%s breaks %v", name, breaks)
		}
		fmt.Fprintf(&b, "──── %s\n%s\n\n", name, strings.TrimRight(strings.Join(lines, "\n"), "\n"))
	}

	keep("top")
	// Move down through the store's features
	for i := range 15 {
		m, _ = drive(m, down)
		keep(fmt.Sprintf("down %d", i+1))
	}
	m, _ = drive(m, space)
	keep("marked")
	// Move back up
	for i := range 3 {
		m, _ = drive(m, up)
		keep(fmt.Sprintf("up %d", i+1))
	}

	golden.RequireEqual(t, b.String())
}

// namedLongStore is the test store under a registry whose name runs wider than a narrow terminal leaves a column.
type namedLongStore struct{ menutest.Lookup }

// Catalog lists the test store's features under any name.
func (s namedLongStore) Catalog(string) ([]menu.Offer, error) {
	return s.Lookup.Catalog(fixture.Store)
}

// Peek lists the test store's features at once, as a catalog read already.
func (s namedLongStore) Peek(store string) ([]menu.Offer, bool, error) {
	catalog, err := s.Catalog(store)
	return catalog, true, err
}

// On the smallest screen a list keeps every state whole and shortens the label and the other columns first: the
// Discover tab with an installed feature from a store with a long name, and the secret choice, every frame within the
// rules of a screen.
func TestScreenListsKeepStatesWholeOnTheSmallestScreen(t *testing.T) {
	t.Setenv("HOME", fixture.UserHome)
	h := homeNamed(t, "running")
	h.Stores, h.Lookup = []string{fixture.LongStore}, namedLongStore{}
	h.Installed = []menu.Installed{{Package: fixture.LongStore + "/" + fixture.Feature, Tag: fixture.Major}}
	var b strings.Builder
	// keep writes the frame and requires it within the rules
	keep := func(name string, m model) {
		p, lines := drawnPage(m)
		// Require every frame within the rules of a screen
		if breaks := screenBreaks(m, p, lines); len(breaks) > 0 {
			t.Errorf("%s breaks %v", name, breaks)
		}
		fmt.Fprintf(&b, "──── %s\n%s\n\n", name, strings.TrimRight(strings.Join(lines, "\n"), "\n"))
	}
	discover, _ := onHome(t, h, 60, 16)
	discover = chosen(t, discover, "feature")
	discover = toTab(t, discover, discover.field.(view), "Discover")
	secret, _ := onHome(t, homeNamed(t, "running"), 60, 16)
	secret, _ = drive(chosen(t, secret, "firewall"), keys(enter, fixture.NewHost, enter, "1", "1")...)

	keep("discover", discover)
	keep("secret", secret)

	golden.RequireEqual(t, b.String())
}
