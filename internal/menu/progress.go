package menu

import "strings"

// Progress is how a command that runs in steps shows itself in place of its output: the title of the change while it
// runs and once it succeeded, the steps it ticks off, and the one step it offers next.
type Progress struct {
	Title, Done string
	Steps       []Step
	// Next is the step the done screen offers, which Enter takes, and nil where the change leads nowhere further.
	Next *NextStep
	// Wait is the step the done screen offers in place of Next where the command reports a step waiting, under the
	// label the command names.
	Wait *NextStep
}

// Step is one step of a command in steps: the key its line names, the words its row shows, and the note its row
// shows while it runs.
type Step struct {
	Key, Name, Note string
	// Why says what keeps the step waiting where the command reports it waits.
	Why string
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

// stepLead leads the line that names a step, and waitLead the line that reports a step waiting.
const (
	stepLead = "::step::"
	waitLead = "::wait::"
)

// StepLine is the line a command prints as it starts a step.
func StepLine(key string) string {
	return stepLead + key
}

// StepOf reads the step a line starts, and reports whether the line starts one.
func StepOf(line string) (string, bool) {
	return strings.CutPrefix(strings.TrimSpace(line), stepLead)
}

// WaitLine is the line a command prints where a step waits, naming the step that takes it on.
func WaitLine(key, label string) string {
	return waitLead + key + " " + label
}

// WaitOf reads the step a line reports waiting and the step that takes it on, and reports whether the line reports
// one.
func WaitOf(line string) (string, string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(line), waitLead)
	key, label, _ := strings.Cut(rest, " ")
	return key, label, ok
}
