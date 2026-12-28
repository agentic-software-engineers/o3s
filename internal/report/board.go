package report

import (
	"fmt"
	"slices"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/status"
)

// Row is a step as the board holds it: its title, where it stands, how far it went, and what it says.
type Row struct {
	Key, Title string
	State      status.Word
	Total      int64
	Count      int64
	Unit       Unit
	// Since is when the step got its size, and Last when it last moved on, which tell how fast it moves.
	Since, Last time.Time
	// Note is what the step takes while it runs, Why what keeps it waiting or the cause it failed with, and Next the
	// command line that takes a waiting step on.
	Note, Why, Next string
}

// Settled reports whether the step settled, done, waiting or failed, after which its row stays as it is.
func (r Row) Settled() bool {
	return r.State == status.Done || r.State == status.Waiting || r.State == status.Failed
}

// Amount says how far a step with a size went: a count of items, or the bytes, the share of the whole, and once they
// moved for a second how fast they move and how long the rest takes, and empty for a step without a size.
func (r Row) Amount() string {
	// Name nothing for a step without a size
	if r.Total <= 0 {
		return ""
	}
	// Count the items a step took of its whole
	if r.Unit != Bytes {
		return fmt.Sprintf("%d/%d", r.Count, r.Total)
	}
	amount := fmt.Sprintf("%d%% · %s of %s", r.Count*100/r.Total, bytesOf(r.Count), bytesOf(r.Total))
	took := r.Last.Sub(r.Since)
	// Say how fast the bytes move and how long the rest takes, once they moved for a while
	if r.Since.IsZero() || took < time.Second || r.Count <= 0 {
		return amount
	}
	speed := float64(r.Count) / took.Seconds()
	left := time.Duration(float64(r.Total-r.Count) / speed * float64(time.Second)).Round(time.Second)
	return fmt.Sprintf("%s · %s/s · %s left", amount, bytesOf(int64(speed)), left)
}

// bytesOf says a number of bytes in the largest binary unit that keeps it above one.
func bytesOf(n int64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	v, i := float64(n), 0
	// Step up a unit while the number stays above one of the next
	for v >= 1024 && i < len(units)-1 {
		v, i = v/1024, i+1
	}
	// Name whole bytes without a fraction
	if i == 0 {
		return fmt.Sprintf("%d %s", n, units[0])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

// Board is where every step of a command stands, built from its events in the order they came, and how the command
// ended once it named that.
type Board struct {
	rows    []Row
	outcome *Outcome
}

// Outcome is how the command ended, and whether it named that yet.
func (b Board) Outcome() (Outcome, bool) {
	// Report a command still under way
	if b.outcome == nil {
		return Outcome{}, false
	}
	return *b.outcome, true
}

// Rows are the board's steps in the order the command laid them out or started them.
func (b Board) Rows() []Row {
	return slices.Clone(b.rows)
}

// Waiting is the step that waits on the user, and whether one does.
func (b Board) Waiting() (Row, bool) {
	i := slices.IndexFunc(b.rows, func(r Row) bool { return r.State == status.Waiting })
	// Report a board where no step waits
	if i < 0 {
		return Row{}, false
	}
	return b.rows[i], true
}

// Apply takes an event onto the board. A settled step stays as it settled, whatever comes after it.
func (b Board) Apply(e Event) Board {
	b.rows = slices.Clone(b.rows)
	// Keep the first outcome the command names
	if e.Kind == OutcomeEvent {
		// Take the outcome where the board lacks one
		if b.outcome == nil {
			b.outcome = &Outcome{Result: e.Result, Summary: e.Text}
		}
		return b
	}
	// Lay out every planned step the board lacks, pending
	if e.Kind == PlanEvent {
		// Add each step the board lacks
		for _, p := range e.Steps {
			// Keep a step the board holds already
			if b.at(p.Key) < 0 {
				b.rows = append(b.rows, Row{Key: p.Key, Title: p.Title, State: status.Pending})
			}
		}
		return b
	}
	i := b.at(e.Key)
	// Start a step the plan left out as a row of its own
	if i < 0 && e.Kind == StartEvent {
		b.rows = append(b.rows, Row{Key: e.Key, State: status.Pending})
		i = len(b.rows) - 1
	}
	// Leave out an event for a step the board lacks, and any event for a step that settled
	if i < 0 || b.rows[i].Settled() {
		return b
	}
	b.rows[i] = b.rows[i].apply(e)
	return b
}

// apply takes an event onto the step it names.
func (r Row) apply(e Event) Row {
	// Move the step by what the event tells
	switch e.Kind {
	case StartEvent:
		r.State = status.Working
		// Take the title the start names
		if e.Title != "" {
			r.Title = e.Title
		}
	case SizeEvent:
		r.Total, r.Unit, r.Since = e.Total, e.Unit, e.At
	case AddEvent:
		r.Count, r.Last = r.Count+e.Count, e.At
	case NoteEvent:
		r.Note = e.Text
	case WaitEvent:
		r.State, r.Why, r.Next, r.Note = status.Waiting, e.Text, e.Next, ""
	case DoneEvent:
		r.State, r.Note = status.Done, ""
	case FailEvent:
		r.State, r.Why, r.Note = status.Failed, e.Text, ""
	case PlanEvent, OutcomeEvent:
		// The board lays out a plan's rows and keeps the outcome itself
	}
	return r
}

// Finish settles the board once its command ended: the step still running as done where the command succeeded and as
// failed where it failed, and every step that never started as done after a success.
func (b Board) Finish(failed bool) Board {
	b.rows = slices.Clone(b.rows)
	// Settle every step still open
	for i, r := range b.rows {
		// Settle the step by how the command ended
		switch {
		case r.Settled():
		case failed && r.State == status.Working:
			b.rows[i].State, b.rows[i].Note = status.Failed, ""
		case !failed:
			b.rows[i].State, b.rows[i].Note = status.Done, ""
		}
	}
	return b
}

// at is where the step under a key stands on the board, and -1 where it lacks one.
func (b Board) at(key string) int {
	return slices.IndexFunc(b.rows, func(r Row) bool { return r.Key == key })
}
