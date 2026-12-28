package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/report"
)

// reportEvents marks a run whose steps go as events to the menu that runs it.
var reportEvents bool

// addEventsFlag adds the flag the menu sets on every command it runs, which reports the command's steps as events.
func addEventsFlag(root *cobra.Command) {
	name := strings.TrimPrefix(report.EventsFlag, "--")
	reportEvents = false
	root.PersistentFlags().BoolVar(&reportEvents, name, false, "report every step as an event, one line of JSON each, for the menu")
	_ = root.PersistentFlags().MarkHidden(name)
}

// reporter is how a command reports its steps: as events for the menu that runs it, and otherwise as lines on its
// error output, which a terminal shows turning while a step runs. The command's own output then shows above the
// running step's line, so every line it writes stays whole.
func reporter(cmd *cobra.Command) *report.Reporter {
	// Hand the steps to the menu that runs the command
	if reportEvents {
		return report.Events(cmd.OutOrStdout())
	}
	errOut := cmd.ErrOrStderr()
	rep := report.Lines(errOut, isTerminal(errOut))
	cmd.SetOut(rep.Above(cmd.OutOrStdout()))
	cmd.SetErr(rep.Above(errOut))
	return rep
}
