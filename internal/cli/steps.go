package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/report"
	"github.com/agentic-software-engineers/o3s/internal/report/lines"
)

// reportEvents marks a run whose steps go as events to the menu that runs it.
var reportEvents bool

// addEventsFlag adds the flag the menu sets on every command it runs, which reports the command's steps as events.
func addEventsFlag(root *cobra.Command) {
	name := strings.TrimPrefix(report.EventsFlag, "--")
	reportEvents, runReport = false, nil
	root.PersistentFlags().BoolVar(&reportEvents, name, false, "report every step as an event, one line of JSON each, for the menu")
	_ = root.PersistentFlags().MarkHidden(name)
}

// runReport is the reporter of the command this run executes, made once the command reports its first step or its
// outcome.
var runReport *report.Reporter

// reporter is how the command reports its steps and how it ended: as events for the menu that runs it, and otherwise
// as lines, the steps on its error output, which a terminal shows turning while a step runs, and the summary on its
// output.
func reporter(cmd *cobra.Command) *report.Reporter {
	// Keep one reporter for the whole run
	if runReport != nil {
		return runReport
	}
	// Hand the steps to the menu that runs the command
	if reportEvents {
		runReport = report.Events(cmd.OutOrStdout())
		return runReport
	}
	out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
	runReport = lines.New(out, errOut, isTerminal(errOut))
	// Hand the events to the menu that runs the command on its terminal as well, in the file it names
	if file := os.Getenv(report.EventsFileEnv); file != "" {
		runReport = runReport.Tee(appending(file))
	}
	return runReport
}

// drawAbove has a command that runs steps write its own output above the running step's line, so every line it
// writes stays whole. A command whose output reaches a prompt or a program of the user's keeps its streams as they are.
func drawAbove(cmd *cobra.Command) {
	rep := reporter(cmd)
	cmd.SetOut(rep.Above(cmd.OutOrStdout()))
	cmd.SetErr(rep.Above(cmd.ErrOrStderr()))
}

// appending is a writer that adds to the file the menu named, opening it for every write, so the file stays closed
// between them.
func appending(file string) io.Writer {
	return writerFunc(func(p []byte) (int, error) {
		f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // the menu names a file it made for this run alone
		// Hand back a file that fails to open
		if err != nil {
			return 0, err
		}
		defer f.Close()
		return f.Write(p)
	})
}

// writerFunc is a function that writes as an io.Writer does.
type writerFunc func(p []byte) (int, error)

// Write hands the bytes to the function.
func (f writerFunc) Write(p []byte) (int, error) {
	return f(p)
}

// changed names the command as one that changed what the summary names, which the run reports as it ends.
func changed(cmd *cobra.Command, format string, args ...any) {
	reporter(cmd).Changed(fmt.Sprintf(format, args...))
}

// current names the command as one that found nothing to do, or showed what it was asked for, with the summary given,
// which may be empty where what the command showed says it all.
func current(cmd *cobra.Command, format string, args ...any) {
	reporter(cmd).Current(fmt.Sprintf(format, args...))
}

// shown names a command that showed what it was asked for as current, where it showed it, and hands its error back.
func shown(cmd *cobra.Command, err error) error {
	// Name the view current where it showed
	if err == nil {
		current(cmd, "")
	}
	return err
}

// outcome names a command that changed what its output names as changed, where it succeeded, and hands its error back.
func outcome(cmd *cobra.Command, err error) error {
	// Name the change where the command succeeded
	if err == nil {
		changed(cmd, "")
	}
	return err
}

// errNoOutcome marks a command that ended without naming how, which every command names once.
var errNoOutcome = errors.New("the command ended without naming its outcome")

// conclude reports how the run ended once: the outcome the command named, the failure it handed back over it, or the
// failure of naming none, and ends the reports. Help, completions and streams name none.
func conclude(cmd *cobra.Command, err error) error {
	rep := runReport
	// Leave help, completions and streams, which report nothing, as they are
	if rep == nil && reportsNothing(cmd) {
		return err
	}
	rep = reporter(cmd)
	_, named := rep.Outcome()
	// Hold a command that succeeded without naming its outcome to it
	if err == nil && !named {
		err = errNoOutcome
	}
	// Name a failure as the outcome, over any the command named before it failed
	if err != nil {
		rep.Failed(err)
	}
	rep.Finish()
	return err
}

// reportsNothing reports whether a command is cobra's help or completion, the version the root prints, or one whose
// output carries a stream of its own.
func reportsNothing(cmd *cobra.Command) bool {
	// Take a missing command as cobra's own
	if cmd == nil {
		return true
	}
	// Take the version the root prints
	if version, _ := cmd.Flags().GetBool("version"); version {
		return true
	}
	// Take the help a flag asks for
	if help, _ := cmd.Flags().GetBool("help"); help {
		return true
	}
	// Take a command whose output carries a stream of its own
	if cmd.Annotations[carriesStreams] == "true" {
		return true
	}
	path := strings.Fields(cmd.CommandPath())
	return slices.ContainsFunc(path, func(word string) bool {
		return word == "help" || word == "completion" || strings.HasPrefix(word, cobra.ShellCompRequestCmd)
	})
}
