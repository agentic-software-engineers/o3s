package tui

import (
	"slices"

	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// progress is where a command in steps stands: the step it runs, and whether it failed there or finished them all.
type progress struct {
	menu.Progress
	// at is the step that runs, the first one from the start.
	at       int
	failed   bool
	finished bool
	// waits is the step the command reports waiting, and label the step it names to take it on.
	waits, label string
}

// newProgress starts a command's steps at the first one.
func newProgress(p menu.Progress) progress {
	return progress{Progress: p}
}

// started moves on to the step the command names, which ticks off every step before it, and stays where it is on a
// step the command leaves unplanned.
func (p progress) started(key string) progress {
	// Move on to a step the command plans
	if i := slices.IndexFunc(p.Steps, func(s menu.Step) bool { return s.Key == key }); i >= 0 {
		p.at = i
	}
	return p
}

// waited marks the step the command reports waiting, with the step it names to take it on.
func (p progress) waited(key, label string) progress {
	p.waits, p.label = key, label
	return p
}

// offered is the step the done screen offers: the one a waiting step names where the change offers it, else the next
// one, and nil where the change offers none.
func (p progress) offered() *menu.NextStep {
	// Offer the step that takes a waiting step on, under the label the command names
	if p.waits != "" && p.Wait != nil {
		w := *p.Wait
		w.Label = p.label
		return &w
	}
	return p.Next
}

// title is the change the steps make, as it runs and once it succeeded.
func (p progress) title() string {
	// Name the change as done once every step succeeded
	if p.finished {
		return p.Done
	}
	return p.Title
}

// rows draws every step as its name and its state: done before the one that runs, working with its note beside the
// one that runs, failed where it failed, and pending on the ones after it. A step the command reports waiting shows
// what it waits on once every step ran.
func (p progress) rows(width int) []string {
	names := 0
	// Measure the longest step's name, so the states line up
	for _, s := range p.Steps {
		names = max(names, ansi.StringWidth(s.Name))
	}
	rows := make([]string, len(p.Steps))
	// Draw every step by where it stands
	for i, s := range p.Steps {
		state := stateView(status.Pending)
		// Name the step's state by where it stands against the one that runs
		switch {
		case p.finished && s.Key == p.waits && p.waits != "":
			state = stateView(status.Waiting) + "  " + dim.Render(s.Why)
		case p.finished || i < p.at:
			state = stateView(status.Done)
		case i == p.at && p.failed:
			state = stateView(status.Failed)
		case i == p.at:
			state = stateView(status.Working)
			// Say what the running step takes beside it
			if s.Note != "" {
				state += "  " + dim.Render(s.Note)
			}
		}
		rows[i] = cut("  "+pad(s.Name, names)+needGap+state, width)
	}
	return rows
}

// next draws the one step the done screen offers, on a row Enter picks.
func (p progress) next(width int) string {
	n := p.offered()
	return cut(pointer.Render("❯ ")+"Next: "+marked.Render(n.Label)+"  "+dim.Render(n.Note), width)
}
