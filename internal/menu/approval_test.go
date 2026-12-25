package menu

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// aHomeAsking is the home above with a window to the fixture's host and the fixture's job waiting for the user, and a
// signing window the user allowed.
func aHomeAsking() Home {
	h := aHome
	policy := json.RawMessage(`{"name":"` + fixture.Job + `","hosts":[{"name":"` + fixture.Host + `","ports":[443]}],"run":["make apply"]}`)
	h.Approvals = []approval.Entry{
		{Window: &approval.Window{Key: fixture.Key, Destination: fixture.SSHHost}, For: time.Hour, ID: fixture.ApprovalID, Asked: fixture.Now, State: status.Pending},
		{Job: &approval.Job{Name: fixture.Job, Step: approval.StepPlan, Project: fixture.GitHost + "/" + fixture.Repo, Policy: policy, Commit: fixture.Commit, PlanHash: fixture.PlanHash}, For: 10 * time.Minute, ID: fixture.OtherApprovalID, Asked: fixture.Now, State: status.Pending},
		{Window: &approval.Window{Key: fixture.Key, Namespace: fixture.Namespace}, For: time.Hour, ID: fixture.ThirdApprovalID, Asked: fixture.Now, Answered: fixture.Now, State: status.Allowed, By: approval.ByUser},
	}
	return h
}

// The approval view shows every entry with its kind, what it opens, for how long, and its state.
func TestTheApprovalViewShowsTheQueue(t *testing.T) {
	q, _ := Next(aHomeAsking(), Answers{}.With("do", []string{"approval"}))

	got := q.Tabs[0].Options
	// Require a row per entry, by its ID
	if len(got) != 3 || got[0].Value != fixture.ApprovalID || got[1].Value != fixture.OtherApprovalID {
		t.Fatalf("rows = %v, want the three entries", got)
	}
	want := []Cell{{Value: "window"}, {Value: fixture.Key + " to " + fixture.SSHHost}, {Value: "1 hour"}, {State: status.Pending}}
	// Require the window's columns
	if diff := cmp.Diff(want, got[0].Columns); diff != "" {
		t.Errorf("window columns (-want +got):\n%s", diff)
	}
}

// The main menu notes how many entries wait for the user.
func TestTheMainMenuNotesThePendingApprovals(t *testing.T) {
	q, _ := Next(aHomeAsking(), nil)

	// Require the approvals first, with the count of the pending ones
	if q.Options[0].Value != "approval" || q.Options[0].Note != "what waits for your answer · 2 pending" {
		t.Errorf("main menu starts with %+v, want the approvals with 2 pending", q.Options[0])
	}
}

// Every approval dialog ends in the command line the CLI runs for it, a window's span among it where the user changed
// it.
func TestEveryApprovalDialogEndsInItsCommand(t *testing.T) {
	dialogs{
		{
			"a window allowed as asked",
			[][]string{{"approval"}, {queueTab, fixture.ApprovalID}, {allow}, {asAsked}, {yes}},
			[]string{"do", "view", "action", "for", ReviewKey},
			[]Command{{Args: []string{"approval", "allow", fixture.ApprovalID}}},
		},
		{
			"a window allowed for longer",
			[][]string{{"approval"}, {queueTab, fixture.ApprovalID}, {allow}, {"8h"}, {yes}},
			[]string{"do", "view", "action", "for", ReviewKey},
			[]Command{{Args: []string{"approval", "allow", fixture.ApprovalID, "--for", "8h"}}},
		},
		{
			"a window allowed for a typed span",
			[][]string{{"approval"}, {queueTab, fixture.ApprovalID}, {allow}, {typed}, {fixture.Duration}, {yes}},
			[]string{"do", "view", "action", "for", "forTyped", ReviewKey},
			[]Command{{Args: []string{"approval", "allow", fixture.ApprovalID, "--for", fixture.Duration}}},
		},
		{
			"a job allowed",
			[][]string{{"approval"}, {queueTab, fixture.OtherApprovalID}, {allow}, {yes}},
			[]string{"do", "view", "action", ReviewKey},
			[]Command{{Args: []string{"approval", "allow", fixture.OtherApprovalID}}},
		},
		{
			"a window denied",
			[][]string{{"approval"}, {queueTab, fixture.ApprovalID}, {deny}, {yes}},
			[]string{"do", "view", "action", ReviewKey},
			[]Command{{Args: []string{"approval", "deny", fixture.ApprovalID}}},
		},
		{
			"a review left",
			[][]string{{"approval"}, {queueTab, fixture.ApprovalID}, {deny}, {""}},
			[]string{"do", "view", "action", ReviewKey},
			nil,
		},
	}.check(t, aHomeAsking())
}

// An answered entry's detail shows its facts and offers no answer.
func TestAnAnsweredEntryOffersNoAnswer(t *testing.T) {
	asked, _ := walk(t, aHomeAsking(), []string{"approval"}, []string{queueTab, fixture.ThirdApprovalID}, []string{back})

	got := asked[2]
	// Require Back alone
	if len(got.Options) != 1 || got.Options[0].Value != back {
		t.Errorf("actions = %v, want Back alone", got.Options)
	}
	// Require the state and who settled it among the facts
	if !slices.Contains(got.Facts, Fact{Label: "State", State: status.Allowed}) || !slices.Contains(got.Facts, Fact{Label: "By", Value: "user"}) {
		t.Errorf("facts = %v, want the state allowed by the user", got.Facts)
	}
}

// Allowing a job's plan reviews its whole policy beside its project, commit and plan hash, field by field, the job and
// its step in the title.
func TestAllowingAJobReviewsItsPolicy(t *testing.T) {
	asked, _ := walk(t, aHomeAsking(), []string{"approval"}, []string{queueTab, fixture.OtherApprovalID}, []string{allow}, []string{""})

	got := asked[3]
	want := []Row{
		{Label: "Project", Value: fixture.GitHost + "/" + fixture.Repo},
		{Label: "Commit", Value: fixture.Commit},
		{Label: "Plan hash", Value: fixture.PlanHash},
		{Label: "Runs for", Value: "10 minutes"},
		{Label: "hosts", Value: `[{"name":"` + fixture.Host + `","ports":[443]}]`},
		{Label: "name", Value: `"` + fixture.Job + `"`},
		{Label: "run", Value: `["make apply"]`},
	}
	// Require the job's rows, its policy's fields sorted
	if diff := cmp.Diff(want, got.Rows); diff != "" {
		t.Errorf("rows (-want +got):\n%s", diff)
	}
	// Require the step in the title and the action that allows
	if !strings.Contains(got.Title, fixture.Job+" "+string(approval.StepPlan)) || got.Action.Verb != "Allow" {
		t.Errorf("action = %+v, want Allow", got.Action)
	}
}
