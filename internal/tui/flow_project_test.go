package tui

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// removingTheProject opens the review of the project's removal, from the home view.
func removingTheProject(t *testing.T, m model) model {
	t.Helper()
	m, _ = drive(inGroup(t, m, "project"), down, down, enter, enter)
	return m
}

// A project's removal holds a name typed back wrong, so the folder stays.
func TestFlowProjectHoldsAWrongName(t *testing.T) {
	m, ran := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(removingTheProject(t, m), keys(fixture.OtherRepo, enter)...)

	// Require the review with the name held
	requireLines(t, m, "Remove "+fixture.Repo+"?")
	// Report a removal run on a wrong name
	if len(*ran) != 0 {
		t.Errorf("ran %v, want nothing", *ran)
	}
}

// A project's removal runs once the name typed back matches.
func TestFlowProjectRemovesOnTheName(t *testing.T) {
	m, ran := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	_, _ = drive(removingTheProject(t, m), keys(fixture.Repo, enter)...)

	// Require the removal run
	if len(*ran) != 1 || (*ran)[0][1] != "rm" {
		t.Errorf("ran %v, want the project removed", *ran)
	}
}
