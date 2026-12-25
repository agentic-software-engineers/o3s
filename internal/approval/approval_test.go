package approval_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// aWindow asks for a window that lets the fixture's key log in to its host for an hour.
func aWindow() approval.Request {
	return approval.Request{Window: &approval.Window{Key: fixture.Key, Destination: fixture.SSHHost}, For: time.Hour}
}

// aSigningWindow asks for a window that lets the fixture's key sign commits for an hour.
func aSigningWindow() approval.Request {
	return approval.Request{Window: &approval.Window{Key: fixture.Key, Namespace: fixture.Namespace}, For: time.Hour}
}

// aJob asks to apply the fixture's job's plan at its commit for an hour.
func aJob() approval.Request {
	policy := json.RawMessage(`{"name":"` + fixture.Job + `"}`)
	return approval.Request{Job: &approval.Job{Name: fixture.Job, Step: approval.StepPlan, Project: fixture.GitHost + "/" + fixture.Repo, Policy: policy, Commit: fixture.Commit, PlanHash: fixture.PlanHash}, For: time.Hour}
}

// aJobPolicy asks to plan the fixture's job at its commit for an hour, before any plan exists.
func aJobPolicy() approval.Request {
	r := aJob()
	r.Job.Step, r.Job.PlanHash = approval.StepPolicy, ""
	return r
}

// A request names its kind by what it asks for.
func TestARequestIsOfTheKindItAsksFor(t *testing.T) {
	cases := map[string]struct {
		r    approval.Request
		want approval.Kind
	}{
		"window":         {aWindow(), approval.KindWindow},
		"signing window": {aSigningWindow(), approval.KindWindow},
		"job":            {aJob(), approval.KindJob},
	}

	// Check every request
	for name, c := range cases {
		got := c.r.Kind()

		// Report a request of another kind
		if got != c.want {
			t.Errorf("%s: Kind() = %q, want %q", name, got, c.want)
		}
	}
}

// A whole window or job with a span passes, a job's plan step with its plan hash and its policy step without one, and
// every request that falls short is invalid.
func TestValidateTakesWholeRequestsAlone(t *testing.T) {
	both := aWindow()
	both.Job = aJob().Job
	twoTargets := aWindow()
	twoTargets.Window.Namespace = fixture.Namespace
	noKey := aWindow()
	noKey.Window.Key = ""
	noPlan := aJob()
	noPlan.Job.PlanHash = ""
	policyWithPlan := aJobPolicy()
	policyWithPlan.Job.PlanHash = fixture.PlanHash
	noStep := aJob()
	noStep.Job.Step = ""
	noProject := aJob()
	noProject.Job.Project = ""
	otherStep := aJob()
	otherStep.Job.Step = "apply"
	noSpan := aJob()
	noSpan.For = 0
	cases := map[string]struct {
		r     approval.Request
		valid bool
	}{
		"window":                             {aWindow(), true},
		"signing window":                     {aSigningWindow(), true},
		"job":                                {aJob(), true},
		"job's policy":                       {aJobPolicy(), true},
		"nothing":                            {approval.Request{For: time.Hour}, false},
		"a window and a job":                 {both, false},
		"a window to a host and a namespace": {twoTargets, false},
		"a window without a key":             {noKey, false},
		"a job without a plan":               {noPlan, false},
		"a job's policy with a plan":         {policyWithPlan, false},
		"a job without a step":               {noStep, false},
		"a job without a project":            {noProject, false},
		"a job at another step":              {otherStep, false},
		"a job without a span":               {noSpan, false},
	}

	// Check every request
	for name, c := range cases {
		err := c.r.Validate()

		// Report a whole request turned away, or a short one taken
		if (err == nil) != c.valid || (err != nil && !errors.Is(err, approval.ErrInvalid)) {
			t.Errorf("%s: Validate() = %v, want valid %v", name, err, c.valid)
		}
	}
}

// A request says what it opens: a key to its host, a key signing in its namespace, or a job at its short commit.
func TestARequestSaysWhatItOpens(t *testing.T) {
	cases := map[string]struct {
		r    approval.Request
		want string
	}{
		"window":         {aWindow(), fixture.Key + " to " + fixture.SSHHost},
		"signing window": {aSigningWindow(), fixture.Key + " signs " + fixture.Namespace},
		"job":            {aJob(), fixture.Job + " plan at " + fixture.Commit[:12]},
		"job's policy":   {aJobPolicy(), fixture.Job + " policy at " + fixture.Commit[:12]},
	}

	// Check every request
	for name, c := range cases {
		got := c.r.Opens()

		// Report other words
		if got != c.want {
			t.Errorf("%s: Opens() = %q, want %q", name, got, c.want)
		}
	}
}

// An allowed entry stays allowed until its span runs out, and has ended from then on.
func TestAnAllowedEntryEndsOnceItsSpanRunsOut(t *testing.T) {
	e := approval.Entry{Request: aWindow(), ID: fixture.ApprovalID, Asked: fixture.Now, Answered: fixture.Now, State: status.Allowed}

	before, after := e.At(fixture.InAnHour.Add(-time.Second)), e.At(fixture.InAnHour)

	// Report an entry that ends early
	if before.State != status.Allowed {
		t.Errorf("At(before the end) = %s, want %s", before.State, status.Allowed)
	}
	// Report an entry that outlasts its span
	if after.State != status.Ended {
		t.Errorf("At(the end) = %s, want %s", after.State, status.Ended)
	}
	// Report an end other than the answer plus the span
	if !e.Until().Equal(fixture.InAnHour) {
		t.Errorf("Until() = %v, want %v", e.Until(), fixture.InAnHour)
	}
}

// A pending or denied entry holds no end, and stays as it is at every moment.
func TestAnUngrantedEntryHoldsNoEnd(t *testing.T) {
	// Check each state that holds no grant
	for _, w := range []status.Word{status.Pending, status.Denied} {
		e := approval.Entry{Request: aWindow(), ID: fixture.ApprovalID, Asked: fixture.Now, State: w}
		// Answer the denied one
		if w == status.Denied {
			e.Answered = fixture.Now
		}

		later := e.At(fixture.InTwoHours)

		// Report an end the entry holds
		if !e.Until().IsZero() {
			t.Errorf("%s: Until() = %v, want none", w, e.Until())
		}
		// Report a state that moved
		if later.State != w {
			t.Errorf("%s: At(later) = %s, want it kept", w, later.State)
		}
	}
}

// An entry reads back from its JSON as it was written, with its kind, what it opens and its span as words.
func TestAnEntryReadsBackFromItsJSON(t *testing.T) {
	e := approval.Entry{Request: aJob(), ID: fixture.ApprovalID, Asked: fixture.Now, Answered: fixture.Now, State: status.Allowed, By: approval.ByUser}

	data, err := json.Marshal(e)
	var back approval.Entry
	// Read the JSON back where it was written
	if err == nil {
		err = json.Unmarshal(data, &back)
	}

	// Stop when the entry fails to go through JSON
	if err != nil {
		t.Fatalf("JSON round trip = %v", err)
	}
	// Report an entry that changed on the way
	if diff := cmp.Diff(e, back); diff != "" {
		t.Errorf("entry after JSON (-want +got):\n%s", diff)
	}
	var shown map[string]any
	_ = json.Unmarshal(data, &shown)
	want := map[string]any{"kind": "job", "opens": fixture.Job + " plan at " + fixture.Commit[:12], "for": "1h0m0s", "until": fixture.InAnHourText, "by": "user"}
	// Check every field a script reads
	for field, value := range want {
		// Report a field written otherwise
		if shown[field] != value {
			t.Errorf("JSON %s = %v, want %v", field, shown[field], value)
		}
	}
}
