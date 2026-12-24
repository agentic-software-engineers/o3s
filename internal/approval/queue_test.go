package approval_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// patience bounds how long a test waits for the user's answer to reach a producer.
const patience = 5 * time.Second

// answers gathers every answer the queue reports.
type answers struct {
	mu   sync.Mutex
	seen []approval.Entry
}

// add keeps one answer.
func (a *answers) add(e approval.Entry) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.seen = append(a.seen, e)
}

// all hands back every answer so far.
func (a *answers) all() []approval.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]approval.Entry(nil), a.seen...)
}

// aQueue makes a queue at the fixture's moment that reports its answers.
func aQueue() (*approval.Queue, *answers) {
	a := &answers{}
	q := approval.New(approval.Options{Now: func() time.Time { return fixture.Now }, Answered: a.add})
	return q, a
}

// asked is what one producer's Ask handed back.
type asked struct {
	e   approval.Entry
	err error
}

// asking files a request from a producer of its own, which waits up to the test's patience, and hands back where its answer arrives once the entry waits.
func asking(ctx context.Context, t *testing.T, q *approval.Queue, r approval.Request) <-chan asked {
	t.Helper()
	before := len(q.List())
	out := make(chan asked, 1)
	go func() {
		e, err := q.Ask(ctx, r, patience)
		out <- asked{e, err}
	}()
	deadline := time.Now().Add(patience)
	// Wait until the entry shows in the queue
	for len(q.List()) == before {
		// Stop once the producer has had time enough to file it
		if time.Now().After(deadline) {
			t.Fatal("Setup: the entry never showed in the queue")
		}
		time.Sleep(time.Millisecond)
	}
	return out
}

// answer waits for the producer's answer.
func answer(t *testing.T, ch <-chan asked) asked {
	t.Helper()
	// Take the answer, or stop once it is overdue
	select {
	case a := <-ch:
		return a
	case <-time.After(patience):
		t.Fatal("the producer never heard an answer")
		return asked{}
	}
}

// A filed request waits in the queue as pending, under the first ID, asked at the moment it was filed.
func TestAFiledRequestWaitsAsPending(t *testing.T) {
	q, _ := aQueue()

	_ = asking(t.Context(), t, q, aWindow())

	got := q.List()
	// Report a queue that holds other than the one entry
	if len(got) != 1 {
		t.Fatalf("List() = %v, want one entry", got)
	}
	e := got[0]
	// Report an entry with another ID, state or moment
	if e.ID != fixture.ApprovalID || e.State != status.Pending || !e.Asked.Equal(fixture.Now) || e.Opens() != aWindow().Opens() {
		t.Errorf("entry = %+v, want %s pending since %v", e, fixture.ApprovalID, fixture.Now)
	}
}

// Allowing an entry hands the producer the allowed entry with its span, and reports the answer once.
func TestAllowHandsTheProducerItsGrant(t *testing.T) {
	q, a := aQueue()
	ch := asking(t.Context(), t, q, aWindow())

	allowed, err := q.Allow(fixture.ApprovalID, 0)
	got := answer(t, ch)

	// Stop when the allow is turned away
	if err != nil {
		t.Fatalf("Allow = %v", err)
	}
	// Report a producer that heard other than the user's grant
	if got.err != nil || got.e.State != status.Allowed || got.e.By != approval.ByUser || got.e.For != time.Hour || !got.e.Until().Equal(fixture.InAnHour) {
		t.Errorf("Ask = %+v, %v, want allowed for an hour", got.e, got.err)
	}
	// Report an answer other than the one allow
	if seen := a.all(); len(seen) != 1 || seen[0].State != status.Allowed || allowed.State != status.Allowed {
		t.Errorf("answers = %+v, want one allowed", seen)
	}
}

// Allowing a window for a span of the user's own opens it for that span.
func TestAllowSetsAWindowsSpan(t *testing.T) {
	q, _ := aQueue()
	ch := asking(t.Context(), t, q, aWindow())

	_, err := q.Allow(fixture.ApprovalID, 2*time.Hour)
	got := answer(t, ch)

	// Report a window that keeps the span it asked for
	if err != nil || got.e.For != 2*time.Hour || !got.e.Until().Equal(fixture.InTwoHours) {
		t.Errorf("Ask = %+v, %v, want allowed for two hours", got.e, err)
	}
}

// A job runs for the span its policy asks, so a span of the user's own is turned away and the job keeps waiting.
func TestAllowTurnsAwayASpanForAJob(t *testing.T) {
	q, a := aQueue()
	_ = asking(t.Context(), t, q, aJob())

	_, err := q.Allow(fixture.ApprovalID, 2*time.Hour)

	// Report a span the job took
	if !errors.Is(err, approval.ErrJobSpan) {
		t.Errorf("Allow(job, span) = %v, want %v", err, approval.ErrJobSpan)
	}
	// Report a job that stopped waiting
	if q.List()[0].State != status.Pending || len(a.all()) != 0 {
		t.Errorf("entry = %+v, want it pending and unanswered", q.List()[0])
	}
}

// Denying an entry hands the producer the denied entry and reports the answer.
func TestDenyRefusesTheProducer(t *testing.T) {
	q, a := aQueue()
	ch := asking(t.Context(), t, q, aJob())

	_, err := q.Deny(fixture.ApprovalID)
	got := answer(t, ch)

	// Report a producer that heard other than the user's refusal
	if err != nil || got.err != nil || got.e.State != status.Denied || got.e.By != approval.ByUser {
		t.Errorf("Ask = %+v, %v after Deny = %v, want denied", got.e, got.err, err)
	}
	// Report an answer other than the one deny
	if seen := a.all(); len(seen) != 1 || seen[0].State != status.Denied {
		t.Errorf("answers = %+v, want one denied", seen)
	}
}

// An entry the user leaves unanswered until the timeout is denied.
func TestAnUnansweredEntryIsDeniedAtItsTimeout(t *testing.T) {
	q, a := aQueue()

	e, err := q.Ask(t.Context(), aWindow(), time.Millisecond)

	// Report a producer that heard other than the timeout's refusal
	if err != nil || e.State != status.Denied || e.By != approval.ByTimeout {
		t.Errorf("Ask = %+v, %v, want denied", e, err)
	}
	// Report a queue that keeps it waiting, or an answer left unreported
	if q.List()[0].State != status.Denied || len(a.all()) != 1 {
		t.Errorf("entry = %+v, want it denied and reported", q.List()[0])
	}
}

// An entry whose producer stops waiting is denied, and the producer hears its context's error.
func TestAnEntryWhoseProducerLeavesIsDenied(t *testing.T) {
	q, _ := aQueue()
	ctx, cancel := context.WithCancel(t.Context())
	ch := asking(ctx, t, q, aWindow())

	cancel()
	got := answer(t, ch)

	// Report a producer that heard other than its context's end
	if !errors.Is(got.err, context.Canceled) || got.e.State != status.Denied || got.e.By != approval.ByCancel {
		t.Errorf("Ask = %+v, %v, want denied with %v", got.e, got.err, context.Canceled)
	}
	// Report a queue that keeps it waiting
	if q.List()[0].State != status.Denied {
		t.Errorf("entry = %+v, want it denied", q.List()[0])
	}
}

// A request that falls short is filed nowhere.
func TestAnInvalidRequestIsFiledNowhere(t *testing.T) {
	q, _ := aQueue()

	_, err := q.Ask(t.Context(), approval.Request{For: time.Hour}, patience)

	// Report a request taken, or a queue that holds it
	if !errors.Is(err, approval.ErrInvalid) || len(q.List()) != 0 {
		t.Errorf("Ask(nothing) = %v with %d entries, want %v and none", err, len(q.List()), approval.ErrInvalid)
	}
}

// An entry is answered once: an unknown ID and a second answer are both turned away.
func TestAnEntryIsAnsweredOnce(t *testing.T) {
	q, a := aQueue()
	ch := asking(t.Context(), t, q, aWindow())
	_, _ = q.Deny(fixture.ApprovalID)
	_ = answer(t, ch)

	_, again := q.Allow(fixture.ApprovalID, 0)
	_, unknown := q.Deny(fixture.OtherApprovalID)

	// Report a second answer taken
	if !errors.Is(again, approval.ErrAnswered) {
		t.Errorf("Allow(answered) = %v, want %v", again, approval.ErrAnswered)
	}
	// Report an unknown ID taken
	if !errors.Is(unknown, approval.ErrNoEntry) {
		t.Errorf("Deny(unknown) = %v, want %v", unknown, approval.ErrNoEntry)
	}
	// Report an answer beyond the first
	if len(a.all()) != 1 {
		t.Errorf("answers = %d, want 1", len(a.all()))
	}
}

// The queue lists its entries in the order they were asked, and keeps the latest answered ones within its bound.
func TestTheQueueKeepsItsLatestAnswers(t *testing.T) {
	q, _ := aQueue()

	// Ask more than the queue keeps, each left unanswered until its timeout
	for range approval.Kept + 1 {
		_, _ = q.Ask(t.Context(), aWindow(), time.Nanosecond)
	}

	got := q.List()
	// Report a queue past its bound
	if len(got) != approval.Kept {
		t.Fatalf("List() holds %d, want %d", len(got), approval.Kept)
	}
	// Report a queue that dropped other than the oldest
	if got[0].ID != fixture.OtherApprovalID || got[len(got)-1].ID != strconv.Itoa(approval.Kept+1) {
		t.Errorf("List() runs %s to %s, want %s to %d", got[0].ID, got[len(got)-1].ID, fixture.OtherApprovalID, approval.Kept+1)
	}
}

// The queue lists an allowed entry whose span has run out as ended.
func TestTheQueueListsARunOutGrantAsEnded(t *testing.T) {
	now := fixture.Now
	var mu sync.Mutex
	q := approval.New(approval.Options{Now: func() time.Time { mu.Lock(); defer mu.Unlock(); return now }})
	ch := asking(t.Context(), t, q, aWindow())
	_, _ = q.Allow(fixture.ApprovalID, 0)
	_ = answer(t, ch)

	mu.Lock()
	now = fixture.InAnHour
	mu.Unlock()

	// Report a grant that outlasts its span
	if got := q.List()[0].State; got != status.Ended {
		t.Errorf("state = %s, want %s", got, status.Ended)
	}
}

// A request with no time to wait is filed nowhere.
func TestAnAskWithoutATimeoutIsFiledNowhere(t *testing.T) {
	q, _ := aQueue()

	_, zero := q.Ask(t.Context(), aWindow(), 0)
	_, negative := q.Ask(t.Context(), aWindow(), -time.Second)

	// Report an ask taken, or a queue that holds it
	if !errors.Is(zero, approval.ErrInvalid) || !errors.Is(negative, approval.ErrInvalid) || len(q.List()) != 0 {
		t.Errorf("Ask(no timeout) = %v, %v with %d entries, want %v and none", zero, negative, len(q.List()), approval.ErrInvalid)
	}
}

// A span below zero is turned away, and the entry keeps waiting.
func TestAllowTurnsAwayANegativeSpan(t *testing.T) {
	q, a := aQueue()
	_ = asking(t.Context(), t, q, aWindow())

	_, err := q.Allow(fixture.ApprovalID, -time.Hour)

	// Report a span taken, or an entry that stopped waiting
	if !errors.Is(err, approval.ErrInvalid) || q.List()[0].State != status.Pending || len(a.all()) != 0 {
		t.Errorf("Allow(negative) = %v, entry %+v, want %v and the entry pending", err, q.List()[0], approval.ErrInvalid)
	}
}
