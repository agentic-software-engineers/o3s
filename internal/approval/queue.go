package approval

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/status"
)

// Kept is how many answered entries the queue keeps for the user to look back on, the oldest going first.
const Kept = 50

// The ways an answer is turned away.
var (
	// ErrNoEntry reports an ID the queue holds no entry under.
	ErrNoEntry = errors.New("no approval with this ID")
	// ErrAnswered reports an entry the user or its timeout has answered already.
	ErrAnswered = errors.New("approval already answered")
	// ErrJobSpan reports a span given to a job, which runs for the span its policy asks.
	ErrJobSpan = errors.New("a job runs for the span its policy asks, --for opens a window alone")
)

// Options are what a queue runs with.
type Options struct {
	// Now tells the time of an ask and an answer, and the clock does where it is empty.
	Now func() time.Time
	// Answered hears every answer once, the user's own and every timeout's, where the options name it.
	Answered func(Entry)
}

// Queue holds the entries that wait for the user's answer, and the latest answered ones, in the order they were
// asked. It is the host's one Asker.
type Queue struct {
	o       Options
	mu      sync.Mutex
	last    int
	entries []*held
}

// held is one entry with the signal its producer waits on.
type held struct {
	entry   Entry
	settled chan struct{}
}

// New makes an empty queue with the options, filling the ones left empty.
func New(o Options) *Queue {
	// Tell the time by the clock while the options leave it empty
	if o.Now == nil {
		o.Now = time.Now
	}
	// Leave the answers unheard while the options name no listener
	if o.Answered == nil {
		o.Answered = func(Entry) {}
	}
	return &Queue{o: o}
}

// Ask files the request and waits until the user answers it, the timeout passes, or the context ends, and hands back
// the entry as answered.
func (q *Queue) Ask(ctx context.Context, r Request, timeout time.Duration) (Entry, error) {
	// Turn away a request that falls short before it is filed
	if err := r.Validate(); err != nil {
		return Entry{}, err
	}
	// Turn away a wait with no time to answer in
	if timeout <= 0 {
		return Entry{}, fmt.Errorf("%w: a timeout above zero", ErrInvalid)
	}
	h := q.file(r)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	// Hand back the user's answer, or deny the entry once the wait ends first
	select {
	case <-h.settled:
		return q.entry(h), nil
	case <-timer.C:
		e, _ := q.settle(h, status.Denied, 0, ByTimeout)
		return e, nil
	case <-ctx.Done():
		e, err := q.settle(h, status.Denied, 0, ByCancel)
		// Hand back the user's answer where it came in just before the context ended
		if err != nil {
			return e, nil
		}
		return e, ctx.Err()
	}
}

// file holds a new pending entry under the next ID, making room by the oldest answered one past the bound.
func (q *Queue) file(r Request) *held {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.last++
	h := &held{
		entry:   Entry{Request: r, ID: strconv.Itoa(q.last), Asked: q.o.Now(), State: status.Pending},
		settled: make(chan struct{}),
	}
	q.entries = append(q.entries, h)
	q.trim()
	return h
}

// trim drops the oldest answered entries past the bound, keeping every pending one.
func (q *Queue) trim() {
	answered := 0
	// Count the answered entries
	for _, h := range q.entries {
		// Count an entry that waits no more
		if h.entry.State != status.Pending {
			answered++
		}
	}
	q.entries = slices.DeleteFunc(q.entries, func(h *held) bool {
		// Drop the oldest answered entries while the count stays past the bound
		if answered > Kept && h.entry.State != status.Pending {
			answered--
			return true
		}
		return false
	})
}

// entry is the held entry as it stands now.
func (q *Queue) entry(h *held) Entry {
	q.mu.Lock()
	defer q.mu.Unlock()
	return h.entry.At(q.o.Now())
}

// List hands back every entry as it stands now, in the order they were asked.
func (q *Queue) List() []Entry {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.o.Now()
	out := make([]Entry, 0, len(q.entries))
	// Take each entry as it stands now
	for _, h := range q.entries {
		out = append(out, h.entry.At(now))
	}
	return out
}

// Allow grants the pending entry under the ID: a window for the span given, or for the span it asked where the span
// is zero, and a job for the span its policy asks.
func (q *Queue) Allow(id string, span time.Duration) (Entry, error) {
	h, err := q.pending(id)
	// Hand back an entry that takes no answer
	if err != nil {
		return Entry{}, err
	}
	// Turn away a span below zero, and any span for a job, which runs for the span its policy asks
	switch {
	case span < 0:
		return Entry{}, fmt.Errorf("%w: a span above zero", ErrInvalid)
	case span != 0 && h.entry.Kind() == KindJob:
		return Entry{}, ErrJobSpan
	}
	return q.settle(h, status.Allowed, span, ByUser)
}

// Deny refuses the pending entry under the ID.
func (q *Queue) Deny(id string) (Entry, error) {
	h, err := q.pending(id)
	// Hand back an entry that takes no answer
	if err != nil {
		return Entry{}, err
	}
	return q.settle(h, status.Denied, 0, ByUser)
}

// pending finds the entry under the ID that waits for its answer.
func (q *Queue) pending(id string) (*held, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	i := slices.IndexFunc(q.entries, func(h *held) bool { return h.entry.ID == id })
	// Turn away an ID the queue holds nothing under
	if i < 0 {
		return nil, fmt.Errorf("%w: %s", ErrNoEntry, id)
	}
	// Turn away an entry answered already
	if q.entries[i].entry.State != status.Pending {
		return nil, fmt.Errorf("%w: %s is %s", ErrAnswered, id, q.entries[i].entry.State)
	}
	return q.entries[i], nil
}

// settle answers a pending entry with the state, the way it settled, and the span where it is above zero, wakes its
// producer and reports the answer. An entry answered meanwhile keeps its first answer.
func (q *Queue) settle(h *held, state status.Word, span time.Duration, by By) (Entry, error) {
	q.mu.Lock()
	// Keep the first answer of an entry answered meanwhile
	if h.entry.State != status.Pending {
		e := h.entry.At(q.o.Now())
		q.mu.Unlock()
		return e, fmt.Errorf("%w: %s is %s", ErrAnswered, e.ID, e.State)
	}
	h.entry.State, h.entry.Answered, h.entry.By = state, q.o.Now(), by
	// Take the user's own span where they gave one
	if span > 0 {
		h.entry.For = span
	}
	close(h.settled)
	q.trim()
	e := h.entry
	q.mu.Unlock()
	q.o.Answered(e)
	return e, nil
}
