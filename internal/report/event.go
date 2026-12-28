package report

import (
	"encoding/json"
	"io"
	"strings"
)

// EventKind is what an event tells about a step.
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
}

// EventsFlag asks a command to report its steps as events, one line of JSON each, for the menu that runs it.
const EventsFlag = "--events"

// lead starts every line that holds an event, which sets it apart from the command's other output.
const lead = `{"report":`

// Events makes a reporter that writes every event as one line of JSON to w.
func Events(w io.Writer) *Reporter {
	enc := json.NewEncoder(w)
	return New(func(e Event) { _ = enc.Encode(e) }, func() {})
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
