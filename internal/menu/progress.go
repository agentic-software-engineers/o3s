package menu

import (
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/status"
)

// Progress is how a command that runs in steps shows itself in place of its output: the title of the change while it
// runs and once it succeeded, the steps it ticks off, and the one step it offers next.
type Progress struct {
	Title, Done string
	Steps       []Step
	// Next is the step the done screen offers, which Enter takes, and nil where the change leads nowhere further.
	Next *NextStep
}

// Step is one step of a command in steps: the key its line names, the words its row shows, and the note its row
// shows while it runs.
type Step struct {
	Key, Name, Note string
	// Ends is the state the step ends in once the command succeeded where it falls short of done, and Why says beside
	// it what keeps it there.
	Ends status.Word
	Why  string
}

// NextStep is the step a change offers next: the command line its row shows, what it does, and the command it runs.
type NextStep struct {
	Label, Note string
	Command     Command
}

// The steps init takes, by the key the line of each names.
const (
	// StepFiles writes the home's files.
	StepFiles = "files"
	// StepVM makes the home's VM and starts it.
	StepVM = "vm"
	// StepHost starts the home's host process.
	StepHost = "host"
	// StepStack readies the home's stack.
	StepStack = "stack"
	// StepBoot starts the home at boot.
	StepBoot = "boot"
)

// StepsFlag asks a command to name each step on a line of its own as it starts it.
const StepsFlag = "--steps"

// stepLead leads the line that names a step.
const stepLead = "::step::"

// StepLine is the line a command prints as it starts a step.
func StepLine(key string) string {
	return stepLead + key
}

// StepOf reads the step a line starts, and reports whether the line starts one.
func StepOf(line string) (string, bool) {
	return strings.CutPrefix(strings.TrimSpace(line), stepLead)
}
