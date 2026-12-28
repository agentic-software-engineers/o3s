package report

import (
	"encoding/json"
	"io"
	"strings"
	"time"
)

// EventKind is what an event tells about a step, or about how the command ended.
type EventKind string

const (
	// PlanEvent lays out the steps a command takes.
	PlanEvent EventKind = "plan"
	// StartEvent starts a step.
	StartEvent EventKind = "start"
	// SizeEvent gives a step its total.
	SizeEvent EventKind = "size"
	// AddEvent moves a step on.
	AddEvent EventKind = "add"
	// NoteEvent says what a running step takes.
	NoteEvent EventKind = "note"
	// WaitEvent settles a step as waiting on the user.
	WaitEvent EventKind = "wait"
	// DoneEvent settles a step as done.
	DoneEvent EventKind = "done"
	// FailEvent settles a step as failed.
	FailEvent EventKind = "fail"
	// OutcomeEvent names how the command ended.
	OutcomeEvent EventKind = "outcome"
)

// Event is one thing a command tells about its steps, written as one line of JSON where the menu reads it.
type Event struct {
	Kind  EventKind `json:"report"`
	Key   string    `json:"key,omitempty"`
	Title string    `json:"title,omitempty"`
	Steps []Planned `json:"steps,omitempty"`
	Total int64     `json:"total,omitempty"`
	Count int64     `json:"count,omitempty"`
	Unit  Unit      `json:"unit,omitempty"`
	// Text is a running step's note, why a step waits, or the cause a step failed with.
	Text string `json:"text,omitempty"`
	// Next is the command line that takes a waiting step on.
	Next string `json:"next,omitempty"`
	// Result is how the command ended, on the event that names it, whose text is the line that says so.
	Result Result `json:"result,omitempty"`
	// At is when a step got its size or moved on, which tells how fast it moves.
	At time.Time `json:"at,omitzero"`
}

// EventsFileEnv names a file a command run on the menu's terminal adds its events to, beside what it draws there, so
// the menu learns how the command ended once it hands the terminal back.
const EventsFileEnv = "O3S_EVENTS_FILE"

// EventsFlag asks a command to report its steps as events, one line of JSON each, for the menu that runs it.
const EventsFlag = "--events"

// lead starts every line that holds an event, which sets it apart from the command's other output.
const lead = `{"report":`

// Events makes a reporter that writes every event as one line of JSON to w.
func Events(w io.Writer) *Reporter {
	enc := json.NewEncoder(w)
	return New(func(e Event) { _ = enc.Encode(e) }, func() {})
}

// Tee hands back a reporter that reports as this one does, and writes every event as one line of JSON to w as well.
func (r *Reporter) Tee(w io.Writer) *Reporter {
	enc := json.NewEncoder(w)
	t := New(func(e Event) {
		r.emit(e)
		_ = enc.Encode(e)
	}, r.close)
	t.above, t.hold = r.above, r.hold
	return t
}

// ReadOutcome reads how a command ended from the events it wrote, one line of JSON each, and whether it named that.
func ReadOutcome(events string) (Outcome, bool) {
	var b Board
	// Take every line that holds an event onto the board
	for line := range strings.Lines(events) {
		// Take a line that holds an event
		if e, ok := Read(line); ok {
			b = b.Apply(e)
		}
	}
	return b.Outcome()
}

// Read reads the event a line holds, and reports whether it holds one.
func Read(line string) (Event, bool) {
	line = strings.TrimSpace(line)
	// Leave a line that holds no event to the command's other output
	if !strings.HasPrefix(line, lead) {
		return Event{}, false
	}
	var e Event
	// Leave a line that fails to read as an event to the other output
	if err := json.Unmarshal([]byte(line), &e); err != nil {
		return Event{}, false
	}
	return e, true
}
