// Package approval holds what waits on the host for the user's answer: a window that lets a key sign toward a
// destination or in a namespace for a while, and a job that runs on the host from a policy at a commit and a plan. A
// producer files an entry through an Asker and waits, and the user allows or denies it.
package approval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/status"
)

// Kind names what an entry opens.
type Kind string

// The kinds of entry, sorted by their word.
const (
	// KindJob is a job that runs on the host.
	KindJob Kind = "job"
	// KindWindow is a window in which a key signs.
	KindWindow Kind = "window"
)

// By names how an entry settled.
type By string

// The ways an entry settles, sorted by their word.
const (
	// ByCancel is an entry denied once its producer stopped waiting.
	ByCancel By = "cancel"
	// ByTimeout is an entry denied once its timeout passed unanswered.
	ByTimeout By = "timeout"
	// ByUser is an entry the user allowed or denied.
	ByUser By = "user"
)

// Step names which part of a job's run an approval opens.
type Step string

// The steps of a job's run, sorted by their word.
const (
	// StepPlan is the plan a job's apply runs, bound to the plan's hash.
	StepPlan Step = "plan"
	// StepPolicy is the job's policy at its commit, which its plan runs under before any plan exists.
	StepPolicy Step = "policy"
)

// ErrInvalid reports a request that names too little, or more than one kind, to file.
var ErrInvalid = errors.New("invalid approval request")

// Window is a key's time to sign toward one destination or in one signature namespace.
type Window struct {
	// Key is the key by its comment or its SHA256 fingerprint in the user's agent.
	Key string `json:"key"`
	// Destination is the host the key logs in to, empty for a window in a namespace.
	Destination string `json:"destination,omitempty"`
	// Namespace is the signature namespace the key signs in, empty for a window toward a destination.
	Namespace string `json:"namespace,omitempty"`
}

// Job is one step of a run on the host from a policy at a commit: its policy before the plan, or its plan, bound to the
// plan's hash, before the apply.
type Job struct {
	// Name is the job's name in the home's settings.
	Name string `json:"name"`
	// Step is the part of the run the approval opens.
	Step Step `json:"step"`
	// Project is the project the job runs in, by its host, owner and name.
	Project string `json:"project"`
	// Policy is the job's whole policy as the home's settings hold it.
	Policy json.RawMessage `json:"policy,omitempty"`
	// Commit is the full commit ID the job runs from.
	Commit string `json:"commit"`
	// PlanHash is the hash of the plan the job applies, which the plan step names and the policy step leaves out.
	PlanHash string `json:"planHash,omitempty"`
}

// Request is what a producer asks the user to allow: exactly one window or job, open for a span of time.
type Request struct {
	// Window is the window asked for, where the request asks for one.
	Window *Window
	// Job is the job asked for, where the request asks for one.
	Job *Job
	// For is how long the window stays open, or how long the job may run.
	For time.Duration
}

// Kind is what the request opens.
func (r Request) Kind() Kind {
	// Name a request for a job as a job
	if r.Job != nil {
		return KindJob
	}
	return KindWindow
}

// Validate reports a request that names exactly one window or job, whole, and a positive span, and names what falls
// short otherwise.
func (r Request) Validate() error {
	// Turn away a request with no span
	if r.For <= 0 {
		return fmt.Errorf("%w: a span of time above zero", ErrInvalid)
	}
	// Check the one kind the request names
	switch {
	case r.Window != nil && r.Job != nil, r.Window == nil && r.Job == nil:
		return fmt.Errorf("%w: exactly one window or job", ErrInvalid)
	case r.Window != nil:
		w := r.Window
		// Require a key with exactly one destination or namespace
		if w.Key == "" || (w.Destination == "") == (w.Namespace == "") {
			return fmt.Errorf("%w: a window names a key and one destination or namespace", ErrInvalid)
		}
	default:
		j := r.Job
		// Require a job's name, project and commit
		if j.Name == "" || j.Project == "" || j.Commit == "" {
			return fmt.Errorf("%w: a job names its policy, project and commit", ErrInvalid)
		}
		// Require a plan hash on the plan step alone
		switch j.Step {
		case StepPlan, StepPolicy:
			// Name the step whose plan hash falls short or stands in excess
			if (j.Step == StepPlan) != (j.PlanHash != "") {
				return fmt.Errorf("%w: the plan step names its plan hash and the policy step none", ErrInvalid)
			}
		default:
			return fmt.Errorf("%w: a job's step is %s or %s", ErrInvalid, StepPlan, StepPolicy)
		}
	}
	return nil
}

// Opens says in a few words what the request opens: a key toward its destination or in its namespace, or a job's step
// at its commit.
func (r Request) Opens() string {
	// Say each kind in its own words
	switch {
	case r.Job != nil:
		return r.Job.Name + " " + string(r.Job.Step) + " at " + shortCommit(r.Job.Commit)
	case r.Window != nil && r.Window.Namespace != "":
		return r.Window.Key + " signs " + r.Window.Namespace
	case r.Window != nil:
		return r.Window.Key + " to " + r.Window.Destination
	}
	return ""
}

// shortCommit is the first twelve characters of a commit ID, enough to tell it apart.
func shortCommit(c string) string {
	// Keep a short ID whole
	if len(c) <= 12 {
		return c
	}
	return c[:12]
}

// Entry is one request in the queue with its ID, when it was asked, and how the user answered.
type Entry struct {
	Request
	// ID names the entry, as the user types it to answer.
	ID string
	// Asked is when the producer filed the entry.
	Asked time.Time
	// Answered is when the entry was allowed or denied, zero while it waits.
	Answered time.Time
	// State is pending while the entry waits, then allowed, denied, or ended once an allowed span has run out.
	State status.Word
	// By names how the entry settled, empty while it waits.
	By By
}

// Until is when an allowed entry's span runs out, zero for an entry the user has yet to allow.
func (e Entry) Until() time.Time {
	// Leave an entry that holds no grant without an end
	if e.Answered.IsZero() || e.State == status.Denied || e.State == status.Pending {
		return time.Time{}
	}
	return e.Answered.Add(e.For)
}

// At is the entry as it stands at a moment: an allowed entry whose span has run out has ended.
func (e Entry) At(now time.Time) Entry {
	// End an allowed entry once its span has run out
	if e.State == status.Allowed && !now.Before(e.Until()) {
		e.State = status.Ended
	}
	return e
}

// entryJSON is an entry as scripts and the control socket read it, its span as a duration like 1h30m0s.
type entryJSON struct {
	ID       string      `json:"id"`
	Kind     Kind        `json:"kind"`
	Opens    string      `json:"opens"`
	For      string      `json:"for"`
	Asked    time.Time   `json:"asked"`
	Answered time.Time   `json:"answered,omitzero"`
	Until    time.Time   `json:"until,omitzero"`
	State    status.Word `json:"state"`
	By       By          `json:"by,omitempty"`
	Window   *Window     `json:"window,omitempty"`
	Job      *Job        `json:"job,omitempty"`
}

// MarshalJSON writes the entry with its kind, what it opens, and its span as a duration.
func (e Entry) MarshalJSON() ([]byte, error) {
	return json.Marshal(entryJSON{
		ID: e.ID, Kind: e.Kind(), Opens: e.Opens(), For: e.For.String(), Asked: e.Asked, Answered: e.Answered,
		Until: e.Until(), State: e.State, By: e.By, Window: e.Window, Job: e.Job,
	})
}

// UnmarshalJSON reads an entry as MarshalJSON writes it.
func (e *Entry) UnmarshalJSON(data []byte) error {
	var j entryJSON
	// Hand back text that fails to read as an entry
	if err := json.Unmarshal(data, &j); err != nil {
		return err
	}
	span, err := time.ParseDuration(j.For)
	// Hand back a span that fails to read
	if err != nil {
		return fmt.Errorf("entry %s: %w", j.ID, err)
	}
	*e = Entry{Window: j.Window, Job: j.Job, For: span, ID: j.ID, Asked: j.Asked, Answered: j.Answered, State: j.State, By: j.By}
	return nil
}

// Asker files a request in the queue and waits for the user's answer. Ask hands back the entry once it is allowed or
// denied, its By naming how it settled. An entry the user leaves unanswered until the timeout is denied by the
// timeout, and an entry whose context ends first is denied by the cancel, with the context's error. A request that
// fails Validate, or a timeout of zero or below, is filed nowhere and hands back ErrInvalid.
type Asker interface {
	Ask(ctx context.Context, r Request, timeout time.Duration) (Entry, error)
}
