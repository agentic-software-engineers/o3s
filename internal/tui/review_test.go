package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// allowReview is a review of a host to allow, its ports and its secret on rows the user edits.
var allowReview = menu.Question{Key: menu.ReviewKey, Kind: menu.Review, Title: "Allow " + fixture.NewHost + "?", Rows: []menu.Row{
	{Label: "Host", Value: fixture.NewHost},
	{Label: "Ports", Value: "443", Edit: "ports"},
	{Label: "Secret", Value: fixture.Secret + " in the header", State: "✓ set", Edit: "secret"},
}, Action: menu.Action{Verb: "Allow", Note: "adds the host to the firewall"}}

// removalReview is a review of a host to remove, which takes something away.
var removalReview = menu.Question{Key: menu.ReviewKey, Kind: menu.Review, Title: "Remove " + fixture.Host + "?", Rows: []menu.Row{
	{Label: "Host", Value: fixture.Host},
}, Action: menu.Action{Verb: "Remove", Note: "takes the host off the firewall", Removes: true}}

// A review draws each value on its own row with its label and its state, then its action with the line that says
// what it does, the action pointed at.
func TestReviewDrawsEachValueOnItsRow(t *testing.T) {
	r := newReview(allowReview)

	got := stripped(r.View(usualWidth, paneLines))

	// Require the rows lined up and the action pointed at below them
	want := strings.Join([]string{
		"  Host     " + fixture.NewHost,
		"  Ports    443",
		"  Secret   " + fixture.Secret + " in the header   ✓ set",
		"",
		"❯ Allow    adds the host to the firewall",
	}, "\n")
	// Report a review drawn otherwise
	if got != want {
		t.Errorf("review =\n%s\nwant\n%s", got, want)
	}
}

// Enter on a row the user edits asks again the question the row shows the answer of.
func TestReviewEditsTheHighlightedRow(t *testing.T) {
	r := newReview(allowReview)

	_, got := press(r, up, enter)

	// Require the secret's question asked again
	if got.outcome != editRow || len(got.values) != 1 || got.values[0] != "secret" {
		t.Errorf("enter on the secret = %+v, want an edit of the secret", got)
	}
}

// Enter on a row the flow fixes stays on the review.
func TestReviewKeepsAFixedRow(t *testing.T) {
	r := newReview(allowReview)

	_, got := press(r, up, up, up, enter)

	// Require the review still asking
	if got.outcome != open {
		t.Errorf("enter on the host = %+v, want the review still asking", got)
	}
}

// The action's key takes the action from any row, and Enter takes it on its own row.
func TestReviewTakesItsActionByItsKeyAndOnItsRow(t *testing.T) {
	r := newReview(allowReview)

	_, byKey := press(r, keys(up, up, "a")...)
	_, onRow := press(r, enter)

	// Require both to take the action
	if byKey.outcome != answered || onRow.outcome != answered {
		t.Errorf("a = %+v, enter = %+v, want both to take the action", byKey, onRow)
	}
}

// A removal starts off its action, on the row that names what goes, so Enter alone takes nothing away.
func TestReviewStartsARemovalOffItsAction(t *testing.T) {
	r := newReview(removalReview)

	_, got := press(r, enter)

	// Require the review still asking with the cursor on what goes
	if got.outcome != open || !strings.HasPrefix(stripped(r.View(usualWidth, paneLines)), "❯ Host") {
		t.Errorf("enter = %+v on\n%s\nwant the review still asking on the host", got, stripped(r.View(usualWidth, paneLines)))
	}
}

// A review's hints name moving, Enter as editing a row the user edits, the action's key by its verb, and Esc.
func TestReviewNamesItsKeys(t *testing.T) {
	onRow, _ := press(newReview(allowReview), up)

	got := footer(usualWidth, onRow.Keys())

	// Require the review's hints
	if want := "↑/↓ move · enter edit · a allow · esc back"; stripped(got) != want {
		t.Errorf("hints = %q, want %q", stripped(got), want)
	}
}

// reviewing are the keys that allow the new host on the HTTPS port for good with no secret, up to the review.
var reviewing = keys("fir", enter, enter, fixture.NewHost, enter, "1", "1", "1")

// Enter on a review's row asks the row's question again, starting from the answer it holds, and answering it returns
// to the review with the new value on its row.
func TestFlowReviewEditsARowInPlace(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(m, reviewing...)
	m, _ = drive(m, up, up, up, enter)

	// Require the ports asked from the answer they hold
	requireLines(t, m, "Ports", "❯ 1. 443           HTTPS (recommended)")

	m, _ = drive(m, typed("2")...)

	// Require the review again with the new ports, the cursor on them
	requireLines(t, m, "Allow "+fixture.NewHost+"?", "  Host     "+fixture.NewHost, "❯ Ports    22, 443", "  Closes   for good", "  Secret   none")
}

// Esc on the question a review's row asks again returns to the review as it was.
func TestFlowReviewKeepsTheValueOnEsc(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(m, reviewing...)
	m, _ = drive(m, up, up, up, enter, down, esc)

	// Require the review with the ports as they were
	requireLines(t, m, "Allow "+fixture.NewHost+"?", "❯ Ports    443")
}

// Taking a review's action runs the change.
func TestFlowReviewRunsTheChangeOnItsAction(t *testing.T) {
	m, ran := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(m, reviewing...)

	_, _ = drive(m, typed("a")...)

	// Require the host allowed
	if len(*ran) != 1 || strings.Join((*ran)[0], " ") != "firewall add "+fixture.NewHost+" --port 443 --yes" {
		t.Errorf("ran %v, want the host allowed", *ran)
	}
}

// A review's action reads in the trail by its verb.
func TestFlowReviewNamesItsActionInTheTrail(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(m, reviewing...)

	m, _ = drive(m, typed("a")...)

	// Require the trail to end in the verb
	if crumbs := m.crumbs(); crumbs[len(crumbs)-1] != "Allow" {
		t.Errorf("trail = %v, want it to end in Allow", crumbs)
	}
}

// changingPorts are the keys that change the first host's ports to the HTTPS port, up to the review.
var changingPorts = keys("fir", enter, down, enter, enter, "1")

// onUnaskedRow is the app on the review of a host's ports with one more row, whose question the dialog went past with
// its default, the cursor on that row.
func onUnaskedRow(t *testing.T) model {
	t.Helper()
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m, _ = drive(m, changingPorts...)
	closes := menu.Question{Key: "for", Kind: menu.Select, Title: "For how long", Numbered: true, Default: []string{"8h"}, Options: []menu.Option{{Value: "1h", Label: "1 hour"}, {Value: "8h", Label: "8 hours"}}}
	m.q.Rows = append(m.q.Rows, menu.Row{Label: "Closes", Value: "in 8 hours", Edit: "for", Question: &closes})
	m.field = newReview(m.q)
	m, _ = drive(m, up)
	return m
}

// Enter on a row whose question the dialog went past asks that question, its default preselected.
func TestFlowReviewEditsARowItNeverAsked(t *testing.T) {
	m := onUnaskedRow(t)

	m, _ = drive(m, enter)

	// Require the row's question from its default
	requireLines(t, m, "For how long", "  1. 1 hour", "❯ 2. 8 hours")
}

// Answering a row's question the dialog went past returns to the review, the answer given.
func TestFlowReviewReturnsFromARowItNeverAsked(t *testing.T) {
	m := onUnaskedRow(t)

	m, _ = drive(m, append([]tea.Msg{enter}, typed("1")...)...)

	// Require the review again with the answer given
	if m.q.Kind != menu.Review || m.answers[len(m.answers)-1].Key != "for" {
		t.Errorf("screen %q after answers %v, want the review after the time", m.q.Key, m.answers)
	}
}

// Esc on a row's question the dialog went past returns to the review on that row, every answer as it was.
func TestFlowReviewKeepsARowItNeverAskedOnEsc(t *testing.T) {
	m := onUnaskedRow(t)
	before := len(m.answers)

	m, _ = drive(m, enter, esc)

	// Require the review on the row with the answers as they were
	if m.q.Kind != menu.Review || len(m.answers) != before || !strings.HasPrefix(stripped(m.field.View(usualWidth, paneLines)), "  Host") {
		t.Errorf("screen %q with %d answers, want the review with %d", m.q.Key, len(m.answers), before)
	}
}
