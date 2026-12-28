package report

import (
	"context"
	"io"
	"sync"
	"time"
)

// reporterKey is the key a context carries its command's reporter under.
type reporterKey struct{}

// WithReporter hands back a context that carries the reporter, so the layers a command calls report their own steps.
func WithReporter(ctx context.Context, r *Reporter) context.Context {
	return context.WithValue(ctx, reporterKey{}, r)
}

// From is the reporter a context carries, and one that drops every step where it carries none.
func From(ctx context.Context) *Reporter {
	// Take the reporter the context carries
	if r, ok := ctx.Value(reporterKey{}).(*Reporter); ok {
		return r
	}
	return Discard()
}

// Running is the step that runs, or a step that reports nothing where none does.
func (r *Reporter) Running() *Step {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Hand back the step that runs
	if r.running != nil {
		return r.running
	}
	return &Step{r: Discard()}
}

// meterEvery is how often a meter moves its step on, so a fast copy sends a few events a second rather than one per
// write.
const meterEvery = 100 * time.Millisecond

// Meter hands back a writer that moves the step on by every byte written to it, a few times a second and once more as
// Flush ends it.
func (s *Step) Meter() *Meter {
	return &Meter{s: s}
}

// Meter counts the bytes a step moves as they are written, and moves the step on by them a few times a second.
type Meter struct {
	mu      sync.Mutex
	s       *Step
	pending int64
	last    time.Time
}

// Write counts the bytes, and moves the step on once a while passed since it last did.
func (m *Meter) Write(p []byte) (int, error) {
	m.mu.Lock()
	m.pending += int64(len(p))
	due := time.Since(m.last) >= meterEvery
	m.mu.Unlock()
	// Move the step on once the while passed
	if due {
		m.Flush()
	}
	return len(p), nil
}

// Flush moves the step on by the bytes counted since it last did.
func (m *Meter) Flush() {
	m.mu.Lock()
	n := m.pending
	m.pending, m.last = 0, time.Now()
	m.mu.Unlock()
	// Move the step on where bytes were counted
	if n > 0 {
		m.s.Add(n)
	}
}

var _ io.Writer = (*Meter)(nil)
