package tui

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// The name of a new job joins the trail, so its policy names the job it is for.
func TestFlowJobNamesTheNewJobInTheTrail(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "running"), usualWidth, usualHeight)

	m, _ = drive(inGroup(t, m, "job"), keys(enter, fixture.OtherJob, enter)...)

	// Require the name in the trail above the policy
	requireLines(t, m, "home / job / Add a job / "+fixture.OtherJob, "", "What is the job's policy?")
}
