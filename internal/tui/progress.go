package tui

import (
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// progress is where a command in steps stands: the step it runs, and whether it failed there or finished them all.
type progress struct {
	menu.Progress
	// at is the step that runs, the first one from the start.
	at       int
	failed   bool
	finished bool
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

// title is the change the steps make, as it runs and once it succeeded.
func (p progress) title() string {
	// Name the change as done once every step succeeded
	if p.finished {
		return p.Done
	}
	return p.Title
}

// rows draws every step as a mark and its words: ticked off before the one that runs, the spinner and the note beside
// the one that runs, a cross where it failed, and a dot on the ones that wait.
func (p progress) rows(spin string, width int) []string {
	rows := make([]string, len(p.Steps))
	// Draw every step by where it stands
	for i, s := range p.Steps {
		mark, words := dim.Render("·"), dim.Render(s.Name)
		// Mark the step by where it stands against the one that runs
		switch {
		case p.finished || i < p.at:
			mark, words = added.Render("✓"), s.Name
		case i == p.at && p.failed:
			mark, words = warning.Render("✗"), s.Name
		case i == p.at:
			mark, words = strings.TrimSpace(spin), s.Name
			// Say what the running step takes beside it
			if s.Note != "" {
				words += "  " + dim.Render(s.Note)
			}
		}
		rows[i] = cut("  "+mark+" "+words, width)
	}
	return rows
}

// next draws the one step the done screen offers, on a row Enter picks.
func (p progress) next(width int) string {
	return cut(pointer.Render("❯ ")+"Next: "+marked.Render(p.Next.Label)+"  "+dim.Render(p.Next.Note), width)
}
