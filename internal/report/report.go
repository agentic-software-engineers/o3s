// Package report is how a command reports the steps it takes: each step by its key and title, with its size where the
// command knows it, from its start until it settles. The CLI and the menu draw the same steps from the same events.
package report

import (
	"io"
	"sync"
	"time"
)

// Unit is what a step's size counts.
type Unit string

const (
	// Items counts the parts of a step, such as the repositories a clone takes.
	Items Unit = "items"
	// Bytes counts the bytes a step moves, such as a download.
	Bytes Unit = "bytes"
)

// Planned is a step a command lays out before it starts: its key and its title.
type Planned struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// Reporter takes the steps a command reports and hands each on as an event, to a stream the menu reads or to the
// command's own terminal.
type Reporter struct {
	mu      sync.Mutex
	emit    func(Event)
	close   func()
	running *Step
	// outcome is how the command ended, once concluded marks it named.
	outcome   Outcome
	concluded bool
	// above hands back a writer whose output shows above the steps, where the reporter draws them on a terminal.
	above func(io.Writer) io.Writer
	// hold runs a function with the steps off the screen, where the reporter draws them on a terminal.
	hold func(func() error) error
}

// New makes a reporter that hands every event to emit, and calls end once the command ends.
func New(emit func(Event), end func()) *Reporter {
	return &Reporter{emit: emit, close: end, above: func(w io.Writer) io.Writer { return w }, hold: func(f func() error) error { return f() }}
}

// NewDrawn makes a reporter that draws its steps on a terminal: it hands every event to emit, calls end once the
// command ends, writes the command's other output through above, and runs a prompt through hold.
func NewDrawn(emit func(Event), end func(), above func(io.Writer) io.Writer, hold func(func() error) error) *Reporter {
	r := New(emit, end)
	r.above, r.hold = above, hold
	return r
}

// Above hands back a writer for the command's other output, which shows above the steps where they show on the same
// terminal.
func (r *Reporter) Above(w io.Writer) io.Writer {
	return r.above(w)
}

// Discard is a reporter that drops every step, for a command run where nobody follows them.
func Discard() *Reporter {
	return New(func(Event) {}, func() {})
}

// Plan lays out the steps the command takes, each pending until it starts.
func (r *Reporter) Plan(steps ...Planned) {
	r.send(Event{Kind: PlanEvent, Steps: steps})
}

// Start starts the step under a key with its title, a planned one or one of its own. The step that ran before it
// settles as done first, so a step's line is final before the next one starts.
func (r *Reporter) Start(key, title string) *Step {
	r.mu.Lock()
	before := r.running
	r.mu.Unlock()
	// Settle the step that ran before this one
	if before != nil {
		before.Done()
	}
	s := &Step{r: r, key: key}
	r.mu.Lock()
	r.running = s
	r.mu.Unlock()
	r.send(Event{Kind: StartEvent, Key: key, Title: title})
	return s
}

// End settles the step still running, as failed where the command ended with an error and as done otherwise, ends the
// reports, and hands the error back.
func (r *Reporter) End(err error) error {
	r.mu.Lock()
	running := r.running
	r.mu.Unlock()
	// Settle the step still running by how the command ended
	switch {
	case running != nil && err != nil:
		running.Fail(err)
	case running != nil:
		running.Done()
	}
	r.close()
	return err
}

// send hands an event on, one at a time.
func (r *Reporter) send(e Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.emit(e)
}

// Step is a step a command runs, which it sizes, moves on and settles.
type Step struct {
	r       *Reporter
	key     string
	settled bool
}

// Pause runs a function that asks the user at the terminal, such as a password prompt, with the step's line off the
// screen until it returns.
func (s *Step) Pause(f func() error) error {
	return s.r.hold(f)
}

// Size gives the step the total it moves towards, in the unit it counts, from now on.
func (s *Step) Size(total int64, u Unit) {
	s.send(Event{Kind: SizeEvent, Total: total, Unit: u, At: time.Now()})
}

// Add moves the step on by the bytes or items it just took.
func (s *Step) Add(n int64) {
	s.send(Event{Kind: AddEvent, Count: n, At: time.Now()})
}

// Note says what the running step takes, beside it.
func (s *Step) Note(text string) {
	s.send(Event{Kind: NoteEvent, Text: text})
}

// Wait settles the step as waiting on the user: why it waits, and the command line that takes it on.
func (s *Step) Wait(why, next string) {
	s.settle(Event{Kind: WaitEvent, Text: why, Next: next})
}

// Done settles the step as done.
func (s *Step) Done() {
	s.settle(Event{Kind: DoneEvent})
}

// Fail settles the step as failed, with its cause.
func (s *Step) Fail(err error) {
	s.settle(Event{Kind: FailEvent, Text: err.Error()})
}

// settle sends the event that settles the step, once, and leaves every later one out.
func (s *Step) settle(e Event) {
	s.r.mu.Lock()
	// Leave a settled step as it settled
	if s.settled {
		s.r.mu.Unlock()
		return
	}
	s.settled = true
	// Forget the step as the one that runs
	if s.r.running == s {
		s.r.running = nil
	}
	s.r.mu.Unlock()
	s.send(e)
}

// send hands an event of the step on, under its key.
func (s *Step) send(e Event) {
	e.Key = s.key
	s.r.send(e)
}
