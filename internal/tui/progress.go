package tui

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/report"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// progress is where a command that reports its steps stands: the steps its events built, and whether it finished.
type progress struct {
	menu.Progress
	board    report.Board
	finished bool
}

// newProgress starts a command's progress before it reported any step.
func newProgress(p menu.Progress) progress {
	return progress{Progress: p}
}

// took takes an event the command reported onto its steps.
func (p progress) took(e report.Event) progress {
	p.board = p.board.Apply(e)
	return p
}

// ended settles the steps once the command ended, as it failed or succeeded.
func (p progress) ended(failed bool) progress {
	p.board = p.board.Finish(failed)
	p.finished = !failed
	return p
}

// offered is the step the done screen offers: the one a waiting step names where the change offers it, else the next
// one, and nil where the change offers none.
func (p progress) offered() *menu.NextStep {
	// Offer the step that takes a waiting step on, under the command line the step names
	if w, waits := p.board.Waiting(); waits && p.Wait != nil {
		next := *p.Wait
		next.Label = w.Next
		return &next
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

// rows draws every step as its title and its state: done, working with how far it went and its note beside it,
// waiting with why, failed, or pending.
func (p progress) rows(width int) []string {
	steps := p.board.Rows()
	names := 0
	// Measure the longest step's title, so the states line up
	for _, s := range steps {
		names = max(names, ansi.StringWidth(s.Title))
	}
	rows := make([]string, len(steps))
	// Draw every step by where it stands
	for i, s := range steps {
		state := stateView(s.State)
		// Say how far a working step went and what it takes
		if s.State == status.Working {
			state += aside(s.Amount()) + aside(s.Note)
		}
		// Say why a waiting step waits
		if s.State == status.Waiting {
			state += aside(s.Why)
		}
		rows[i] = cut("  "+pad(s.Title, names)+needGap+state, width)
	}
	return rows
}

// aside sets a text apart after a state, dimmed, and leaves an empty text out.
func aside(text string) string {
	// Leave an empty text out
	if text == "" {
		return ""
	}
	return "  " + dim.Render(text)
}

// next draws the one step the done screen offers, on a row Enter picks.
func (p progress) next(width int) string {
	n := p.offered()
	return cut(pointer.Render("❯ ")+"Next: "+marked.Render(n.Label)+"  "+dim.Render(n.Note), width)
}
