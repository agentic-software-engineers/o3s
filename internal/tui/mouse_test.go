package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// lineOn is the line of a field's view that holds the text given, drawn within the width and height given.
func lineOn(t *testing.T, f field, text string, width, height int) int {
	t.Helper()
	lines := strings.Split(stripped(f.View(width, height)), "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, text) })
	// Stop at a field that lacks the text
	if i < 0 {
		t.Fatalf("view lacks %q:\n%s", text, strings.Join(lines, "\n"))
	}
	return i
}

// clickOn clicks the line of a field's view that holds the text given.
func clickOn(t *testing.T, f field, text string) (field, result) {
	t.Helper()
	f = f.Fit(usualWidth, paneLines)
	return press(f, clickMsg{line: lineOn(t, f, text, usualWidth, paneLines), width: usualWidth, height: paneLines})
}

// A click on a row takes it as Enter takes the row under the cursor: a choice answers with it, a multi-select marks
// it, and a view's tab answers with it or marks it where the tab takes marks.
func TestAClickOnARowTakesIt(t *testing.T) {
	_, chose := clickOn(t, newChoice(groups), "secret")
	marking, _ := clickOn(t, newMulti(features), "codex")
	_, picked := clickOn(t, newView(aView), fixture.OtherHost)
	discover, _ := press(newView(aView), right)
	discovering, _ := clickOn(t, discover, fixture.Feature)

	got := [][]string{chose.values, listOf(marking).marked(), picked.values, listOf(discovering).marked()}

	// Report rows taken other than the ones clicked
	if diff := cmp.Diff([][]string{{"secret"}, {"codex"}, {"Allowed", fixture.OtherHost}, {fixture.Feature, fixture.OtherFeature}}, got); diff != "" {
		t.Errorf("taken (-want +got):\n%s", diff)
	}
}

// A click on the detail below the highlighted row takes that row, the detail being part of it.
func TestAClickOnARowsDetailTakesTheRow(t *testing.T) {
	_, r := clickOn(t, newChoice(groups), "allow hosts")

	// Require the row the detail belongs to
	if !slices.Equal(r.values, []string{"firewall"}) {
		t.Errorf("values = %q, want the row of the detail", r.values)
	}
}

// A click on an option below a detail whose fact spans two lines takes that option, every list counting the lines
// above its rows as the screen shows them.
func TestAClickBelowAFactOfTwoLinesTakesItsOption(t *testing.T) {
	q := menu.Question{Key: "action", Kind: menu.Select, Title: "What now?", Facts: []menu.Fact{{Label: "Path", Value: "first\nsecond"}}, Options: []menu.Option{{Value: "keep"}, {Value: "remove"}}}

	_, r := clickOn(t, newChoice(q), "remove")

	// Require the option clicked
	if !slices.Equal(r.values, []string{"remove"}) {
		t.Errorf("values = %q, want remove", r.values)
	}
}

// A click beside the rows, such as on a view's search box, leaves the field as it is.
func TestAClickBesideTheRowsLeavesTheFieldAsItIs(t *testing.T) {
	f := field(newView(aView)).Fit(usualWidth, paneLines)

	after, r := press(f, clickMsg{line: 0, width: usualWidth, height: paneLines})

	// Require no answer and the view unchanged
	if r.outcome != open || stripped(after.View(usualWidth, paneLines)) != stripped(f.View(usualWidth, paneLines)) {
		t.Errorf("outcome = %v, view:\n%s", r.outcome, stripped(after.View(usualWidth, paneLines)))
	}
}

// The menu asks the terminal to report clicks, so a click or a tap on a page selects what it lands on.
func TestTheMenuAsksForClicks(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	// Require mouse reporting on
	if mode := m.View().MouseMode; mode != tea.MouseModeCellMotion {
		t.Errorf("MouseMode = %v, want cell motion", mode)
	}
}

// A click or a tap on a row of the menu opens it, as moving to the row and pressing Enter does.
func TestAClickOnAMenuRowOpensIt(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	y := slices.IndexFunc(screen(m), func(l string) bool { return strings.HasPrefix(l, "  The cage ") })
	// Stop at a menu that lacks the row
	if y < 0 {
		t.Fatalf("screen lacks the cage row:\n%s", strings.Join(screen(m), "\n"))
	}

	clicked, _ := drive(m, tea.MouseClickMsg{X: 4, Y: y, Button: tea.MouseLeft})
	keyed := chosen(t, m, "cage")

	// Require the screen Enter on the row opens
	if diff := cmp.Diff(screen(keyed), screen(clicked)); diff != "" {
		t.Errorf("screen after the click (-want +got):\n%s", diff)
	}
}

// A click off the rows, or with another button than the first, leaves the menu where it is.
func TestAClickOffTheRowsLeavesTheMenuAsItIs(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	y := slices.Index(screen(m), "  cage")

	masthead, _ := drive(m, tea.MouseClickMsg{X: 4, Y: 0, Button: tea.MouseLeft})
	right, _ := drive(m, tea.MouseClickMsg{X: 4, Y: y, Button: tea.MouseRight})

	// Require the screen unchanged by either click
	for _, after := range []model{masthead, right} {
		// Report a screen the click changed
		if diff := cmp.Diff(screen(m), screen(after)); diff != "" {
			t.Errorf("screen after the click (-want +got):\n%s", diff)
		}
	}
}
