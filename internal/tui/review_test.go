package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// allowReview is a review of a host to allow, its ports and its secret on rows the user edits.
var allowReview = menu.Question{Key: menu.ReviewKey, Kind: menu.Review, Title: "Allow " + fixture.NewHost + "?", Rows: []menu.Row{
	{Label: "Host", Value: fixture.NewHost},
	{Label: "Ports", Value: "443", Edit: "ports"},
	{Label: "Secret", Value: fixture.Secret + " in the header", State: status.Set, Edit: "secret"},
}, Action: menu.Action{Verb: "Allow", Note: "adds the host to the firewall"}}

// removalReview is a review of a host to remove, which takes something away.
var removalReview = menu.Question{Key: menu.ReviewKey, Kind: menu.Review, Title: "Remove " + fixture.Host + "?", Rows: []menu.Row{
	{Label: "Host", Value: fixture.Host},
}, Action: menu.Action{Verb: "Remove", Note: "takes the host off the firewall"}}

// projectRemoval is a review of a project to remove, which loses data and asks for the name typed back.
var projectRemoval = menu.Question{Key: menu.ReviewKey, Kind: menu.Review, Title: "Remove " + fixture.Repo + "?", Rows: []menu.Row{
	{Label: "Project", Value: fixture.Repo},
}, Action: menu.Action{Verb: "Remove", Note: "deletes the folder", Typed: fixture.Repo}}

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

// The cursor passes over a row the flow fixes, so Enter edits the row above it.
func TestReviewPassesOverAFixedRow(t *testing.T) {
	r := newReview(allowReview)

	_, got := press(r, up, up, up, enter)

	// Require the ports edited, the host passed over
	if got.outcome != editRow || got.values[0] != "ports" {
		t.Errorf("enter after three ups = %+v, want an edit of the ports", got)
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

// A removal shows its rows read-only with the cursor on its verb, so Enter takes it from the start.
func TestReviewKeepsARemovalsRowsReadOnly(t *testing.T) {
	r := newReview(removalReview)

	moved, got := press(r, up, enter)

	// Require the rows unpointed and the removal taken
	if view := stripped(moved.View(usualWidth, paneLines)); got.outcome != answered || !strings.HasPrefix(view, "  Host") {
		t.Errorf("enter = %+v on\n%s\nwant the removal taken from its verb", got, view)
	}
}

// A review draws a row's state by its symbol and its word, a value that waits as plainly as one that holds.
func TestReviewDrawsARowsStateByItsWord(t *testing.T) {
	q := allowReview
	q.Rows = []menu.Row{{Label: "Secret", Value: fixture.Secret, State: status.Waiting, Edit: "secret"}}

	got := stripped(newReview(q).View(usualWidth, paneLines))

	// Require the state's symbol before its word
	if want := "  Secret   " + fixture.Secret + "   ! waiting"; !strings.Contains(got, want+"\n") {
		t.Errorf("review =\n%s\nwant the row %q", got, want)
	}
}

// A removal that loses data leaves the name empty and says beside it what to type, so the line reads apart from a
// typed name without color.
func TestReviewSaysWhatToTypeBesideAnEmptyName(t *testing.T) {
	got := stripped(newReview(projectRemoval).View(usualWidth, paneLines))

	// Require the empty name with the line that names what to type
	if want := "❯ Name      type " + fixture.Repo + " to remove"; !strings.Contains(got, want+"\n") {
		t.Errorf("review =\n%s\nwant the row %q", got, want)
	}
}

// A removal that loses data holds its verb until the name typed back matches.
func TestReviewHoldsARemovalUntilTheNameMatches(t *testing.T) {
	r := newReview(projectRemoval)

	_, got := press(r, append(typed(fixture.OtherRepo), enter)...)

	// Require the review still asking
	if got.outcome != open {
		t.Errorf("enter on %s = %+v, want the review still asking", fixture.OtherRepo, got)
	}
}

// A removal that loses data takes its verb on Enter once the name typed back matches, handing the name on.
func TestReviewTakesARemovalOnceTheNameMatches(t *testing.T) {
	r := newReview(projectRemoval)

	_, got := press(r, append(typed(fixture.Repo), enter)...)

	// Require the removal taken with the name
	if got.outcome != answered || len(got.values) != 2 || got.values[1] != fixture.Repo {
		t.Errorf("enter on %s = %+v, want the removal with the name", fixture.Repo, got)
	}
}

// A removal that loses data types its verb's key into the name, as the name takes every letter.
func TestReviewTypesTheVerbsKeyIntoTheName(t *testing.T) {
	r := newReview(projectRemoval)

	f, got := press(r, typed("r")...)

	// Require the letter typed and nothing taken
	if got.outcome != open || !strings.Contains(stripped(f.View(usualWidth, paneLines)), "Name      r") {
		t.Errorf("r = %+v on\n%s\nwant the letter in the name", got, stripped(f.View(usualWidth, paneLines)))
	}
}

// A removal that loses data names only Esc while the name typed back differs, since Enter takes nothing yet.
func TestReviewHoldsBackItsVerbUntilTheNameMatches(t *testing.T) {
	// Check the hints with the name empty and with a name that differs
	for _, name := range []string{"", fixture.OtherRepo} {
		r, _ := press(newReview(projectRemoval), typed(name)...)

		got := stripped(footer(usualWidth, true, r.Keys()))

		// Require Esc alone
		if want := "esc back"; got != want {
			t.Errorf("hints with %q = %q, want %q", name, got, want)
		}
	}
}

// A removal that loses data names Enter as taking its verb once the name typed back matches, and Esc.
func TestReviewNamesTheKeysOfATypedRemoval(t *testing.T) {
	r, _ := press(newReview(projectRemoval), typed(fixture.Repo)...)

	got := stripped(footer(usualWidth, true, r.Keys()))

	// Require Enter by the verb and Esc
	if want := "enter remove · esc back"; got != want {
		t.Errorf("hints = %q, want %q", got, want)
	}
}

// A review's hints name moving, Enter as editing a row the user edits, the action's key by its verb, and Esc.
func TestReviewNamesItsKeys(t *testing.T) {
	onRow, _ := press(newReview(allowReview), up)

	got := footer(usualWidth, true, onRow.Keys())

	// Require the review's hints
	if want := "↑/↓ move · enter edit · a allow · esc back"; stripped(got) != want {
		t.Errorf("hints = %q, want %q", stripped(got), want)
	}
}

// reviewing allows the new host on the HTTPS port for good with no secret, from the home view up to the review.
func reviewing(t *testing.T, m model) model {
	t.Helper()
	m, _ = drive(inGroup(t, m, "firewall"), keys(enter, fixture.NewHost, enter, "1", "1", "1")...)
	return m
}

// Enter on a review's row asks the row's question again, starting from the answer it holds, and answering it returns
// to the review with the new value on its row.
func TestFlowReviewEditsARowInPlace(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m = reviewing(t, m)
	m, _ = drive(m, up, up, up, enter)

	// Require the ports asked from the answer they hold
	requireLines(t, m, "Which ports?", "❯ 1. 443   recommended", "       HTTPS")

	m, _ = drive(m, typed("2")...)

	// Require the review again with the new ports, the cursor on them
	requireLines(t, m, "Allow "+fixture.NewHost+"?", "  Host     "+fixture.NewHost, "❯ Ports    22, 443", "  Closes   for good", "  Secret   none")
}

// Esc on the question a review's row asks again returns to the review as it was.
func TestFlowReviewKeepsTheValueOnEsc(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m = reviewing(t, m)
	m, _ = drive(m, up, up, up, enter, down, esc)

	// Require the review with the ports as they were
	requireLines(t, m, "Allow "+fixture.NewHost+"?", "❯ Ports    443")
}

// Taking a review's action runs the change.
func TestFlowReviewRunsTheChangeOnItsAction(t *testing.T) {
	m, ran := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m = reviewing(t, m)

	_, _ = drive(m, typed("a")...)

	// Require the host allowed
	if len(*ran) != 1 || strings.Join((*ran)[0], " ") != "firewall add "+fixture.NewHost+" --port 443 --yes" {
		t.Errorf("ran %v, want the host allowed", *ran)
	}
}

// The trail stops at the action and the name the user gave, the other answers left to the review's rows, on the
// review and after it alike.
func TestFlowReviewTrailStopsAtTheActionAndTheName(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m = reviewing(t, m)
	onReview := stripped(m.trail())

	m, _ = drive(m, typed("a")...)

	// Require the trail of the action on both screens
	if want := "home / firewall / Allowed / Allow a host / " + fixture.NewHost; onReview != want || stripped(m.trail()) != want {
		t.Errorf("trail = %q then %q, want %q", onReview, stripped(m.trail()), want)
	}
}

// changingPorts changes the first host's ports to the HTTPS port, from the home view up to the review.
func changingPorts(t *testing.T, m model) model {
	t.Helper()
	m, _ = drive(inGroup(t, m, "firewall"), keys(down, enter, enter, "1")...)
	return m
}

// onUnaskedRow is the app on the review of a host's ports with one more row, whose question the dialog went past with
// its default, the cursor on that row.
func onUnaskedRow(t *testing.T) model {
	t.Helper()
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)
	m = changingPorts(t, m)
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

// A row edited after the dialog went past its question keeps its answer where the user then changes an earlier row,
// so the review comes back with both edits. The test builds the row by hand and guards every review with a row the
// dialog went past, such as init's.
func TestFlowReviewKeepsAnEditedRowFromAChangedEarlierRow(t *testing.T) {
	m := onUnaskedRow(t)
	closes := m.q.Rows[len(m.q.Rows)-1]
	m, _ = drive(m, append([]tea.Msg{enter}, typed("1")...)...)
	// Draw the review with the row again, as a menu that shows it on every review would
	m.q.Rows = append(m.q.Rows, closes)
	m.field = newReview(m.q)

	m, _ = drive(m, up, up, enter)
	m, _ = drive(m, typed("2")...)

	// Require the review again with the time the user picked kept
	got := slices.IndexFunc(m.answers, func(a menu.Answer) bool { return a.Key == "for" })
	if m.q.Kind != menu.Review || got < 0 || m.answers[got].Values[0] != "1h" {
		t.Errorf("screen %q after answers %v, want the review with the time kept", m.q.Key, m.answers)
	}
}

// longReview is a review with more rows than a small screen holds, none of which the user edits.
var longReview = menu.Question{Key: menu.ReviewKey, Kind: menu.Review, Title: "Allow " + fixture.Job + "?", Rows: []menu.Row{
	{Label: "Job", Value: fixture.Job},
	{Label: "Commit", Value: fixture.Commit},
	{Label: "Plan hash", Value: fixture.PlanHash},
	{Label: "hosts", Value: fixture.Host},
	{Label: "run", Value: fixture.Message},
}, Action: menu.Action{Verb: "Allow", Note: "runs the job"}}

// A review taller than its room shows the rows from the top with the action below them, and the arrows bring every
// row into view.
func TestALongReviewScrollsThroughItsRows(t *testing.T) {
	r := newReview(longReview).Fit(usualWidth, 4)

	first := stripped(r.View(usualWidth, 4))
	r, _ = press(r, up)
	last := stripped(r.View(usualWidth, 4))

	// Require the first rows and the action within the room, lined up with every row
	if want := "  Job         " + fixture.Job + "\n  Commit      " + fixture.Commit + "\n\n❯ Allow       runs the job"; first != want {
		t.Errorf("review =\n%s\nwant\n%s", first, want)
	}
	// Require the last row pointed at and in view
	if !strings.HasPrefix(last, "  hosts") || !strings.Contains(last, "❯ run") {
		t.Errorf("review after up =\n%s\nwant the last rows with run pointed at", last)
	}
	// Require Enter left off the hints on a row the user leaves as it is
	if slices.ContainsFunc(r.Keys(), func(k key.Binding) bool { return k.Help().Desc == "edit" }) {
		t.Errorf("keys = %v, want no edit on a fixed row", r.Keys())
	}
}
