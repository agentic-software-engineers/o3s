package report

import "errors"

// Result is how a command ended: it changed something, found everything as it should be, or failed.
type Result string

const (
	// Changed marks a command that changed what it names.
	Changed Result = "changed"
	// Current marks a command that found nothing to do, or showed what it was asked for.
	Current Result = "current"
	// Failed marks a command that failed, with the cause it names.
	Failed Result = "failed"
)

// Outcome is how a command ended and the line that says so.
type Outcome struct {
	Result  Result
	Summary string
}

// Changed names the command as one that changed what the summary names, which its end reports. The first outcome a
// command names stands, and a failure stands over any.
func (r *Reporter) Changed(summary string) {
	r.name(Outcome{Result: Changed, Summary: summary}, false)
}

// Current names the command as one that found nothing to do, or showed what it was asked for, with the summary given.
func (r *Reporter) Current(summary string) {
	r.name(Outcome{Result: Current, Summary: summary}, false)
}

// Failed names the command as one that failed with the error given, over any outcome it named before.
func (r *Reporter) Failed(err error) {
	r.name(Outcome{Result: Failed, Summary: err.Error()}, true)
}

// Outcome is how the command ended, and whether it named an ending yet.
func (r *Reporter) Outcome() (Outcome, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.outcome, r.concluded
}

// Finish ends the command: it settles the step still running by the outcome, as failed after a failure and as done
// otherwise, ends the reports, and reports the outcome once, where the command named one.
func (r *Reporter) Finish() {
	o, named := r.Outcome()
	var err error
	// Fail the step still running with the failure
	if named && o.Result == Failed {
		err = errors.New(o.Summary)
	}
	_ = r.End(err)
	// Report the outcome the command named
	if named {
		r.send(Event{Kind: OutcomeEvent, Result: o.Result, Text: o.Summary})
	}
}

// name keeps the outcome given where the command named none yet, or over any where it overrides.
func (r *Reporter) name(o Outcome, overrides bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Keep the outcome named first, a failure aside
	if r.concluded && !overrides {
		return
	}
	r.outcome, r.concluded = o, true
}
