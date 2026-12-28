package cli_test

import (
	"bufio"
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/report"
)

// A command run for the menu reports each step as an event on its output.
func TestACommandRunForTheMenuReportsItsStepsAsEvents(t *testing.T) {
	aHome(t)
	var out, errOut strings.Builder

	status := cli.Run(t.Context(), []string{"autostart", "disable", report.EventsFlag}, cli.Streams{In: strings.NewReader(""), Out: &out, Err: &errOut})

	// Stop when the command fails
	if status != 0 {
		t.Fatalf("Run() = %d, stderr:\n%s", status, errOut.String())
	}
	var kinds []report.EventKind
	lines := bufio.NewScanner(strings.NewReader(out.String()))
	// Collect every event the command reported
	for lines.Scan() {
		// Keep only the lines that read back as events
		if e, ok := report.Read(lines.Text()); ok {
			kinds = append(kinds, e.Kind)
		}
	}
	want := []report.EventKind{report.StartEvent, report.DoneEvent, report.OutcomeEvent}
	// Require the step to start and settle as done, then the outcome
	if !slices.Equal(kinds, want) {
		t.Errorf("events = %v, want %v, output:\n%s", kinds, want, out.String())
	}
}

// A command run on its own reports its steps as lines on its error output.
func TestACommandRunOnItsOwnReportsItsStepsAsLines(t *testing.T) {
	aHome(t)

	status, errOut := run(t, "autostart", "disable")

	// Require the settled step on the error output
	if status != 0 || !strings.Contains(errOut, "✓ ") {
		t.Errorf("Run() = %d, stderr:\n%s, want a settled step", status, errOut)
	}
}
