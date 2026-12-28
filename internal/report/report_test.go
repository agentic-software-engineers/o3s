package report_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/report"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// recorded is a reporter that keeps every event it takes, in order.
func recorded() (*report.Reporter, *[]report.Event) {
	var events []report.Event
	return report.New(func(e report.Event) { events = append(events, e) }, func() {}), &events
}

// kinds are the kinds of the events given, in order.
func kinds(events []report.Event) []report.EventKind {
	out := make([]report.EventKind, len(events))
	// Take the kind of every event
	for i, e := range events {
		out[i] = e.Kind
	}
	return out
}

// board is the board the events given build.
func board(events []report.Event) report.Board {
	var b report.Board
	// Take every event onto the board in order
	for _, e := range events {
		b = b.Apply(e)
	}
	return b
}

// states are the states of a board's rows, in order.
func states(b report.Board) []status.Word {
	var out []status.Word
	// Take the state of every row
	for _, r := range b.Rows() {
		out = append(out, r.State)
	}
	return out
}

// Starting a step settles the step that ran before it, so its line is final before the next one starts.
func TestStartingAStepSettlesTheOneBeforeIt(t *testing.T) {
	r, events := recorded()
	r.Start(fixture.StepKey, fixture.StepTitle)

	r.Start(fixture.OtherStepKey, fixture.OtherStepTitle)

	want := []report.EventKind{report.StartEvent, report.DoneEvent, report.StartEvent}
	// Require the first step done before the second starts
	if got := kinds(*events); !slices.Equal(got, want) || (*events)[1].Key != fixture.StepKey {
		t.Errorf("events = %v, want %v with the first step done", *events, want)
	}
}

// A step settles once, and everything it reports after that stays out of the events.
func TestAStepSettlesOnce(t *testing.T) {
	r, events := recorded()
	s := r.Start(fixture.StepKey, fixture.StepTitle)
	s.Done()

	s.Fail(errors.New(fixture.Refusal))

	want := []report.EventKind{report.StartEvent, report.DoneEvent}
	// Require the failure after the step settled left out
	if got := kinds(*events); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

// Ending a reporter after a success settles the step still running as done.
func TestEndingSettlesTheRunningStep(t *testing.T) {
	r, events := recorded()
	r.Start(fixture.StepKey, fixture.StepTitle)

	_ = r.End(nil)

	// Require the running step done
	if got := kinds(*events); got[len(got)-1] != report.DoneEvent {
		t.Errorf("events = %v, want the last one done", got)
	}
}

// Ending a reporter after a failure settles the step still running as failed and hands the failure back.
func TestEndingOnAFailureFailsTheRunningStep(t *testing.T) {
	r, events := recorded()
	r.Start(fixture.StepKey, fixture.StepTitle)
	cause := errors.New(fixture.StepTitle)

	got := r.End(cause)

	// Require the failure handed back
	if !errors.Is(got, cause) {
		t.Errorf("End() = %v, want %v", got, cause)
	}
	// Require the running step failed
	if k := kinds(*events); k[len(k)-1] != report.FailEvent {
		t.Errorf("events = %v, want the last one failed", k)
	}
}

// The board shows a plan's steps pending until each starts.
func TestTheBoardShowsPlannedStepsPending(t *testing.T) {
	r, events := recorded()
	r.Plan(report.Planned{Key: fixture.StepKey, Title: fixture.StepTitle}, report.Planned{Key: fixture.OtherStepKey, Title: fixture.OtherStepTitle})

	r.Start(fixture.StepKey, fixture.StepTitle)

	want := []status.Word{status.Working, status.Pending}
	// Require the first step working and the second pending
	if got := states(board(*events)); !slices.Equal(got, want) {
		t.Errorf("states = %v, want %v", got, want)
	}
}

// A settled row stays as it settled, whatever event names its step after that.
func TestASettledRowStaysAsItSettled(t *testing.T) {
	b := board([]report.Event{{Kind: report.StartEvent, Key: fixture.StepKey, Title: fixture.StepTitle}, {Kind: report.DoneEvent, Key: fixture.StepKey}})

	b = b.Apply(report.Event{Kind: report.StartEvent, Key: fixture.StepKey, Title: fixture.OtherStepTitle})

	// Require the row done under its first title
	if rows := b.Rows(); rows[0].State != status.Done || rows[0].Title != fixture.StepTitle {
		t.Errorf("row = %+v, want done as %s", rows[0], fixture.StepTitle)
	}
}

// A step that waits keeps why it waits and the command line that takes it on.
func TestAWaitingStepKeepsWhyAndWhatTakesItOn(t *testing.T) {
	r, events := recorded()
	s := r.Start(fixture.StepKey, fixture.StepTitle)

	s.Wait(fixture.Refusal, fixture.InitStep)

	row, ok := board(*events).Waiting()
	// Require the waiting step with its reason and its command line
	if !ok || row.Why != fixture.Refusal || row.Next != fixture.InitStep {
		t.Errorf("waiting = %+v, %v, want %s and %s", row, ok, fixture.Refusal, fixture.InitStep)
	}
}

// A command that ended in failure marks the step that ran failed and leaves the steps after it pending.
func TestFinishingAFailureMarksTheRunningStepFailed(t *testing.T) {
	b := board([]report.Event{
		{Kind: report.PlanEvent, Steps: []report.Planned{{Key: fixture.StepKey, Title: fixture.StepTitle}, {Key: fixture.OtherStepKey, Title: fixture.OtherStepTitle}}},
		{Kind: report.StartEvent, Key: fixture.StepKey},
	})

	b = b.Finish(true)

	want := []status.Word{status.Failed, status.Pending}
	// Require the running step failed and the next one pending
	if got := states(b); !slices.Equal(got, want) {
		t.Errorf("states = %v, want %v", got, want)
	}
}

// A command that succeeded marks every step done, the ones it never named among them.
func TestFinishingASuccessMarksEveryStepDone(t *testing.T) {
	b := board([]report.Event{
		{Kind: report.PlanEvent, Steps: []report.Planned{{Key: fixture.StepKey, Title: fixture.StepTitle}, {Key: fixture.OtherStepKey, Title: fixture.OtherStepTitle}}},
		{Kind: report.StartEvent, Key: fixture.StepKey},
	})

	b = b.Finish(false)

	want := []status.Word{status.Done, status.Done}
	// Require every step done
	if got := states(b); !slices.Equal(got, want) {
		t.Errorf("states = %v, want %v", got, want)
	}
}

// A step that moves bytes says its share and both sizes, and a step of items its count.
func TestARowSaysHowFarItWent(t *testing.T) {
	tests := []struct {
		name string
		row  report.Row
		want string
	}{
		{"bytes", report.Row{Total: fixture.StepBytes, Count: fixture.StepBytes / 2, Unit: report.Bytes}, "50% · 768.0 KiB of 1.5 MiB"},
		{"bytes moving", report.Row{Total: fixture.StepBytes, Count: fixture.StepBytes / 2, Unit: report.Bytes, Since: time.Unix(0, 0), Last: time.Unix(2, 0)}, "50% · 768.0 KiB of 1.5 MiB · 384.0 KiB/s · 2s left"},
		{"items", report.Row{Total: 3, Count: 1, Unit: report.Items}, "1/3"},
		{"no size", report.Row{}, ""},
	}
	// Check every kind of size
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.row.Amount()

			// Require the amount the size reads as
			if got != tt.want {
				t.Errorf("Amount() = %q, want %q", got, tt.want)
			}
		})
	}
}

// An event a reporter writes reads back as the same event, and a line of other output reads as none.
func TestAnEventReadsBack(t *testing.T) {
	var out bytes.Buffer
	r := report.Events(&out)
	r.Start(fixture.StepKey, fixture.StepTitle)

	e, ok := report.Read(out.String())
	_, other := report.Read(`{"hosts":[]}`)

	// Require the event back and the other line left alone
	if !ok || e.Kind != report.StartEvent || e.Key != fixture.StepKey || e.Title != fixture.StepTitle || other {
		t.Errorf("Read = %+v, %v and %v for other output, want the start of %s", e, ok, other, fixture.StepKey)
	}
}

// A command names how it ended once at its end: the first ending stands, and the step still running settles before it.
func TestACommandNamesHowItEndedOnce(t *testing.T) {
	r, events := recorded()
	r.Start(fixture.StepKey, fixture.StepTitle)

	r.Changed(fixture.Message)
	r.Current(fixture.OtherStepTitle)
	r.Finish()

	got, ok := r.Outcome()
	// Require the step settled, then the one ending
	if want := []report.EventKind{report.StartEvent, report.DoneEvent, report.OutcomeEvent}; !slices.Equal(kinds(*events), want) {
		t.Errorf("events = %v, want %v", kinds(*events), want)
	}
	// Require the first ending
	if !ok || got != (report.Outcome{Result: report.Changed, Summary: fixture.Message}) {
		t.Errorf("Outcome() = %+v, %v, want the change", got, ok)
	}
}

// A failure fails the step still running and ends the command with its cause, over a change it named before.
func TestAFailureEndsTheCommandWithItsCause(t *testing.T) {
	r, events := recorded()
	r.Start(fixture.StepKey, fixture.StepTitle)

	r.Changed(fixture.StepTitle)
	r.Failed(errors.New(fixture.Message))
	r.Finish()

	b := board(*events)
	got, _ := b.Outcome()
	// Require the step failed and the outcome naming the cause
	if !slices.Equal(states(b), []status.Word{status.Failed}) || got != (report.Outcome{Result: report.Failed, Summary: fixture.Message}) {
		t.Errorf("states = %v, outcome = %+v, want the step failed and the cause", states(b), got)
	}
}

// A meter moves its step on by every byte written to it, a few times a second, the rest once it flushes.
func TestAMeterMovesItsStepOnByTheBytesWritten(t *testing.T) {
	r, events := recorded()
	m := r.Start(fixture.StepKey, fixture.StepTitle).Meter()

	// Write the bytes in many small writes
	for range fixture.StepBytes / 1024 {
		_, _ = m.Write(make([]byte, 1024))
	}
	m.Flush()

	adds := 0
	// Count the events that moved the step on
	for _, e := range *events {
		// Count an event that moved the step on
		if e.Kind == report.AddEvent {
			adds++
		}
	}
	// Require every byte counted in few events
	if got := board(*events).Rows()[0].Count; got != fixture.StepBytes || adds > 3 {
		t.Errorf("count = %d in %d events, want %d in a few", got, adds, fixture.StepBytes)
	}
}

// A context carries the command's reporter to the layers it calls, and one without it reports nothing.
func TestAContextCarriesTheReporter(t *testing.T) {
	r, events := recorded()
	ctx := report.WithReporter(t.Context(), r)

	report.From(ctx).Start(fixture.StepKey, fixture.StepTitle)
	report.From(t.Context()).Start(fixture.OtherStepKey, fixture.OtherStepTitle).Done()

	// Require the step of the carried reporter alone
	if got := kinds(*events); !slices.Equal(got, []report.EventKind{report.StartEvent}) {
		t.Errorf("events = %v, want the one start", got)
	}
}
