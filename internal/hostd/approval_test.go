package hostd_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// patience bounds how long a test waits for an answer to reach the producer.
const patience = 5 * time.Second

// aQueueAsking serves the control socket with a queue that holds a window to the fixture's host and the fixture's job,
// both pending, and hands back the place and the answers their producers hear.
func aQueueAsking(t *testing.T) (hostd.Place, <-chan approval.Entry) {
	t.Helper()
	p := aPlace(t)
	q := approval.New(approval.Options{Now: func() time.Time { return fixture.Now }})
	serveControl(t, p, hostd.Info{Version: fixture.Version}, true, nil, hostd.Controls{Approvals: q})
	heard := make(chan approval.Entry, 2)
	requests := []approval.Request{
		{Window: &approval.Window{Key: fixture.Key, Destination: fixture.SSHHost}, For: time.Hour},
		{Job: &approval.Job{Name: fixture.Job, Step: approval.StepPlan, Project: fixture.GitHost + "/" + fixture.Repo, Commit: fixture.Commit, PlanHash: fixture.PlanHash}, For: time.Hour},
	}
	// File each request in turn, so the IDs follow their order
	for i, r := range requests {
		go func() {
			e, _ := q.Ask(t.Context(), r, patience)
			heard <- e
		}()
		deadline := time.Now().Add(patience)
		// Wait until the request shows in the queue
		for len(q.List()) <= i {
			// Stop once the producer has had time enough to file it
			if time.Now().After(deadline) {
				t.Fatal("Setup: the request never showed in the queue")
			}
			time.Sleep(time.Millisecond)
		}
	}
	return p, heard
}

// The control socket lists the queue's entries as they wait.
func TestControlListsTheApprovals(t *testing.T) {
	p, _ := aQueueAsking(t)

	got, err := hostd.Approvals(t.Context(), p.Control())

	// Stop when the list fails to arrive
	if err != nil {
		t.Fatalf("Approvals = %v", err)
	}
	// Report a list other than the two pending entries in their order
	if len(got) != 2 || got[0].Kind() != approval.KindWindow || got[1].Kind() != approval.KindJob || got[0].State != status.Pending {
		t.Errorf("Approvals = %+v, want the window then the job, pending", got)
	}
}

// Allowing a window through the control socket grants it for the user's span, and the producer hears it.
func TestControlAllowsAWindowForTheUsersSpan(t *testing.T) {
	p, heard := aQueueAsking(t)

	e, err := hostd.Allow(t.Context(), p.Control(), fixture.ApprovalID, 2*time.Hour)

	// Report an allow that failed, or a span other than the user's
	if err != nil || e.State != status.Allowed || e.For != 2*time.Hour {
		t.Errorf("Allow = %+v, %v, want allowed for two hours", e, err)
	}
	// Report a producer that heard other than the grant
	if got := <-heard; got.State != status.Allowed || got.ID != fixture.ApprovalID {
		t.Errorf("producer heard %+v, want %s allowed", got, fixture.ApprovalID)
	}
}

// The control socket turns away a span for a job, an unknown ID, and a second answer, each as its own error.
func TestControlTurnsAwayAnswersThatDoNotFit(t *testing.T) {
	p, _ := aQueueAsking(t)

	_, span := hostd.Allow(t.Context(), p.Control(), fixture.OtherApprovalID, time.Hour)
	_, unknown := hostd.Deny(t.Context(), p.Control(), fixture.Commit)
	_, first := hostd.Deny(t.Context(), p.Control(), fixture.OtherApprovalID)
	_, again := hostd.Allow(t.Context(), p.Control(), fixture.OtherApprovalID, 0)

	// Report each answer that slipped through or failed otherwise
	if !errors.Is(span, approval.ErrJobSpan) || !errors.Is(unknown, approval.ErrNoEntry) || first != nil || !errors.Is(again, approval.ErrAnswered) {
		t.Errorf("span %v, unknown %v, first %v, again %v, want %v, %v, nil, %v", span, unknown, first, again, approval.ErrJobSpan, approval.ErrNoEntry, approval.ErrAnswered)
	}
}

// The control socket turns away a span below zero as a bad request, and the window keeps waiting.
func TestControlTurnsAwayANegativeSpan(t *testing.T) {
	p, _ := aQueueAsking(t)

	_, err := hostd.Allow(t.Context(), p.Control(), fixture.ApprovalID, -time.Hour)
	got, _ := hostd.Approvals(t.Context(), p.Control())

	// Report a span taken, or a window that stopped waiting
	if err == nil || !strings.Contains(err.Error(), "400") || got[0].State != status.Pending {
		t.Errorf("Allow(negative) = %v, entry %+v, want a bad request and the window pending", err, got[0])
	}
}
