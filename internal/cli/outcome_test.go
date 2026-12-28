package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/report"
)

// concluded runs a command's ending as a run for the menu does, and hands back the outcomes its events name.
func concluded(t *testing.T, body func(cmd *cobra.Command) error) []report.Outcome {
	t.Helper()
	var out bytes.Buffer
	cmd := &cobra.Command{Use: "change"}
	cmd.SetOut(&out)
	reportEvents, runReport = true, nil
	t.Cleanup(func() { reportEvents, runReport = false, nil })

	_ = conclude(cmd, body(cmd))

	var outcomes []report.Outcome
	// Take every outcome the events name
	for line := range strings.Lines(out.String()) {
		// Take a line that names an outcome
		if e, ok := report.Read(line); ok && e.Kind == report.OutcomeEvent {
			outcomes = append(outcomes, report.Outcome{Result: e.Result, Summary: e.Text})
		}
	}
	return outcomes
}

// Every command ends in exactly one outcome: the one it names, its failure, or the failure of naming none.
func TestEveryCommandEndsInExactlyOneOutcome(t *testing.T) {
	tests := []struct {
		name string
		body func(cmd *cobra.Command) error
		want report.Outcome
	}{
		{name: "changed", body: func(cmd *cobra.Command) error { changed(cmd, "%s", fixture.Message); return nil }, want: report.Outcome{Result: report.Changed, Summary: fixture.Message}},
		{name: "current", body: func(cmd *cobra.Command) error { current(cmd, "%s", fixture.Message); return nil }, want: report.Outcome{Result: report.Current, Summary: fixture.Message}},
		{name: "named twice", body: func(cmd *cobra.Command) error {
			changed(cmd, "%s", fixture.Message)
			current(cmd, "%s", fixture.StepTitle)
			return nil
		}, want: report.Outcome{Result: report.Changed, Summary: fixture.Message}},
		{name: "failed", body: func(*cobra.Command) error { return errors.New(fixture.Message) }, want: report.Outcome{Result: report.Failed, Summary: fixture.Message}},
		{name: "failed after a change", body: func(cmd *cobra.Command) error {
			changed(cmd, "%s", fixture.StepTitle)
			return errors.New(fixture.Message)
		}, want: report.Outcome{Result: report.Failed, Summary: fixture.Message}},
		{name: "none named", body: func(*cobra.Command) error { return nil }, want: report.Outcome{Result: report.Failed, Summary: errNoOutcome.Error()}},
	}
	// Check every way a command ends
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := concluded(t, tt.body)

			// Require the one outcome
			if len(got) != 1 || got[0] != tt.want {
				t.Errorf("outcomes = %+v, want only %+v", got, tt.want)
			}
		})
	}
}
