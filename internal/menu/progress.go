package menu

// Progress is how a command that reports its steps shows itself in place of its output: the title of the change while
// it runs and once it succeeded, and the one step it offers next. The steps themselves come from the command.
type Progress struct {
	Title, Done string
	// Next is the step the done screen offers, which Enter takes, and nil where the change leads nowhere further.
	Next *NextStep
	// Wait is the step the done screen offers in place of Next where the command reports a step waiting, under the
	// command line the waiting step names.
	Wait *NextStep
}

// NextStep is the step a change offers next: the command line its row shows, what it does, and the command it runs.
type NextStep struct {
	Label, Note string
	Command     Command
}
