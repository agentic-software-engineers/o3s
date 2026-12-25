package menu

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// Values the approval view and an entry's detail answer with.
const (
	queueTab = "Queue"
	allow    = "allow"
	deny     = "deny"
	// asAsked keeps the span a window asked for.
	asAsked = "+asked"
)

// ApprovalHeader labels an entry's row, piped and in the approval view.
var ApprovalHeader = []string{"ID", "KIND", "OPENS", "FOR", "STATE"}

// ApprovalRow is how an entry shows in a row of the queue, piped or in its view: its kind, what it opens, for how
// long, and its state.
func ApprovalRow(e approval.Entry) []Cell {
	return []Cell{{Value: string(e.Kind())}, {Value: e.Opens()}, {Value: ApprovalSpan(e)}, {State: e.State}}
}

// ApprovalSpan says how long an entry opens for, the way a sentence says it.
func ApprovalSpan(e approval.Entry) string {
	return spoken(e.For)
}

// approvalView shows the queue of what waits for the user's answer, and the latest answers.
func approvalView(h Home) Question {
	t := Tab{Name: queueTab, About: "What the cage waits for you to allow or deny.", Empty: "Nothing waits for your answer.", Header: ApprovalHeader}
	// Show every entry with its kind, what it opens, its span and its state
	for _, e := range h.Approvals {
		t.Options = append(t.Options, Option{Value: e.ID, Columns: ApprovalRow(e)})
	}
	return Question{Key: "view", Kind: View, Title: "Approval", Role: "Approval", Tabs: []Tab{t}}
}

// approvalDialog asks how to answer an entry, starting at the queue's view.
func approvalDialog(h Home, a Answers) (Question, bool) {
	// Show the view first
	if !a.has("view") {
		return approvalView(h), false
	}
	_, picked := view(a)
	i := slices.IndexFunc(h.Approvals, func(e approval.Entry) bool { return len(picked) > 0 && e.ID == picked[0] })
	// End an empty pick, or one the queue no longer holds
	if i < 0 {
		return Question{}, true
	}
	e := h.Approvals[i]
	// Show the entry's facts, with the answers an entry that waits takes
	if !a.has("action") {
		var actions []Option
		// Offer the answers while the entry waits
		if e.State == status.Pending {
			actions = []Option{{Value: allow, Label: "Allow"}, {Value: deny, Label: "Deny"}}
		}
		return detail(e.Opens(), approvalFacts(e), actions...), false
	}
	// Follow the answer the user chose
	switch a.get("action") {
	case allow:
		// Ask a window's span before its review
		if e.Kind() == approval.KindWindow {
			// Ask the span while it awaits an answer
			if q, open := spanQuestion(e)(h, a); open {
				return q, false
			}
		}
		return ask(a, allowEntryReview(e, a))
	case deny:
		return ask(a, review("Deny "+e.Opens()+"?", "The cage hears the refusal at once.", entryRows(e), Action{Verb: "Deny", Note: "refuses the " + string(e.Kind())}))
	}
	return Question{}, true
}

// spanQuestion asks how long a window stays open, starting at the span it asked for, and reports whether it asks.
func spanQuestion(e approval.Entry) func(Home, Answers) (Question, bool) {
	return func(h Home, a Answers) (Question, bool) {
		// Ask the span first, the window's own on top
		if !a.has("for") {
			q, _ := forQuestion(false, nil)(h, a)
			q.Options = append([]Option{{Value: asAsked, Label: "As asked", Note: "closes on its own in " + spoken(e.For)}}, q.Options...)
			q.Default = []string{asAsked}
			return q, true
		}
		return forQuestion(false, nil)(h, a)
	}
}

// allowEntryReview shows what allowing an entry opens: a window with its span, which the user edits, or a job with
// its commit, plan hash, span and whole policy field by field, the shared review of a job's policy.
func allowEntryReview(e approval.Entry, a Answers) Question {
	rows := entryRows(e)
	// Show a window's span on a row the user edits
	if e.Kind() == approval.KindWindow {
		closes := "in " + spoken(e.For)
		// Name the span the user picked or typed in place of the asked one
		if span := chosenSpan(a); span != "" {
			closes = "in " + span
			// Speak a span that reads as one
			if d, err := time.ParseDuration(span); err == nil {
				closes = "in " + spoken(d)
			}
		}
		rows = append(rows, Row{Label: "Closes", Value: closes, Edit: "for"})
		return review("Allow "+e.Opens()+"?", "The key signs here until the window closes.", rows, Action{Verb: "Allow", Note: "opens the window"})
	}
	rows = append(rows, Row{Label: "Runs for", Value: spoken(e.For)})
	rows = append(rows, policyRows(e.Job.Policy)...)
	return review("Allow "+e.Opens()+"?", "The job runs once on the host with exactly this policy and plan.", rows, Action{Verb: "Allow", Note: "runs the job"})
}

// entryRows are the rows that name what an entry opens: a window's key and its destination or namespace, or a job's
// project, commit and the plan hash its plan step binds, the job and its step named in the entry's title.
func entryRows(e approval.Entry) []Row {
	// Name the key and where it signs for a window
	if w := e.Window; w != nil {
		rows := []Row{{Label: "Key", Value: w.Key}}
		// Name the destination, or the namespace of a window that signs
		if w.Namespace != "" {
			return append(rows, Row{Label: "Namespace", Value: w.Namespace})
		}
		return append(rows, Row{Label: "Destination", Value: w.Destination})
	}
	j := e.Job
	rows := []Row{{Label: "Project", Value: j.Project}, {Label: "Commit", Value: j.Commit}}
	// Name the plan hash the plan step binds
	if j.PlanHash != "" {
		rows = append(rows, Row{Label: "Plan hash", Value: j.PlanHash})
	}
	return rows
}

// policyRows shows each field of a job's policy on a row of its own, sorted by name, its value as compact JSON.
func policyRows(policy json.RawMessage) []Row {
	var fields map[string]json.RawMessage
	// Show no rows for a policy that reads as no object
	if err := json.Unmarshal(policy, &fields); err != nil {
		return nil
	}
	rows := make([]Row, 0, len(fields))
	// Show every field by its name
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		var compact bytes.Buffer
		// Show a value that fails to compact as it stands
		if err := json.Compact(&compact, fields[name]); err != nil {
			compact.Reset()
			compact.Write(fields[name])
		}
		rows = append(rows, Row{Label: name, Value: compact.String()})
	}
	return rows
}

// approvalFacts are the facts an entry's detail shows.
func approvalFacts(e approval.Entry) []Fact {
	var facts []Fact
	// Name what the entry opens, row by row
	for _, r := range entryRows(e) {
		facts = append(facts, Fact{Label: r.Label, Value: r.Value})
	}
	facts = append(facts, Fact{Label: "For", Value: spoken(e.For)}, Fact{Label: "Asked", Value: e.Asked.Local().Format(time.DateTime)}, Fact{Label: "State", State: e.State})
	// Name how a settled entry settled
	if e.By != "" {
		facts = append(facts, Fact{Label: "By", Value: string(e.By)})
	}
	return facts
}

// chosenSpan is the span the user picked or typed for a window, and empty where they kept the one it asked for.
func chosenSpan(a Answers) string {
	// Keep the window's own span
	if a.get("for") == asAsked {
		return ""
	}
	return chosenFor(a)
}

// approvalPlan builds the command that answers the entry the user picked, once they took the review.
func approvalPlan(a Answers) []Command {
	_, picked := view(a)
	// Leave the entry as it waits where the user steps back or leaves the review
	if len(picked) == 0 || !confirmed(a) {
		return nil
	}
	// Build the answer the user chose
	switch a.get("action") {
	case allow:
		args := []string{"approval", "allow", picked[0]}
		// Name the span the user gave a window
		if span := chosenSpan(a); span != "" {
			args = append(args, "--for", span)
		}
		return []Command{{Args: args}}
	case deny:
		return []Command{{Args: []string{"approval", "deny", picked[0]}}}
	}
	return nil
}

// pendingCount names how many entries wait for the user's answer.
func pendingCount(entries []approval.Entry) string {
	n := 0
	// Count every entry that waits
	for _, e := range entries {
		// Count an entry in the pending state
		if e.State == status.Pending {
			n++
		}
	}
	return fmt.Sprintf("%d pending", n)
}
