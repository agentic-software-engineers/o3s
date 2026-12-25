package menu

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// aJob is a job that plans on main and applies the approved plan with one feature, a key, a secret for each phase, a
// plain value, one host and two returns.
var aJob = config.Job{
	Name:     fixture.Job,
	Project:  fixture.Project,
	From:     config.FromMain,
	Approve:  []string{config.ApprovePolicy, config.ApprovePlan},
	Features: []string{fixture.Feature},
	Plan:     []string{fixture.InitStep, fixture.PlanStep},
	PlanFile: fixture.PlanFile,
	Apply:    []string{fixture.InitStep, fixture.ApplyStep},
	Limits:   config.JobLimits{Time: fixture.JobTime, CPUs: fixture.JobCPUs, Memory: fixture.JobMemory, PIDs: fixture.JobPIDs},
	Keys:     []config.JobKey{{Name: fixture.AgeKey, Decrypts: []string{fixture.SecretsFile}}},
	Secrets: []config.JobSecret{
		{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}, Methods: []string{fixture.Method}, Host: fixture.Subdomain, Ports: []int{fixture.Port}, Phases: []string{config.PlanPhase}},
		{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}, Host: fixture.Subdomain, Phases: []string{config.ApplyPhase}},
	},
	Plain:     []string{fixture.PlainName},
	Hosts:     []config.JobHost{{Name: fixture.Subdomain, Ports: []int{fixture.Port}}},
	Providers: []string{fixture.Host},
	Returns:   []string{fixture.EncryptedState, config.ReturnLog},
}

// aHomeWithAJob is aHome with aJob in its settings.
func aHomeWithAJob() Home {
	h := aHome
	h.Jobs = []config.Job{aJob}
	return h
}

// The main menu offers the jobs with how many the home holds.
func TestTheMainMenuCountsTheJobs(t *testing.T) {
	q, _ := Next(aHomeWithAJob(), Answers{})

	var note string
	// Find the jobs' entry
	for _, o := range q.Options {
		// Take the note of the jobs' entry
		if o.Value == "job" {
			note = o.Note
		}
	}

	// Require the count in the note
	if !strings.HasSuffix(note, "· 1") {
		t.Errorf("job note = %q, want it to end in the count", note)
	}
}

// The job view offers to add a job, and shows every job in the columns the piped list shows.
func TestTheJobViewShowsEveryJob(t *testing.T) {
	q, _ := Next(aHomeWithAJob(), Answers{}.With("do", []string{"job"}))

	tab := q.Tabs[0]

	// Require one row per job, under the shared header, with the shared columns
	if diff := cmp.Diff([]Option{{Value: add, Label: "+ Add a job…"}, {Value: fixture.Job, Columns: JobRow(aJob)}}, tab.Options); diff != "" || !cmp.Equal(JobHeader, tab.Header) {
		t.Errorf("job tab header %v, options (-want +got):\n%s", tab.Header, diff)
	}
}

// A job shows the same row piped and in its view: its ref, its features, how many hosts it reaches and what it
// returns, counted so the row fits a small terminal.
func TestJobRowShowsAJobTheSameEverywhere(t *testing.T) {
	bare := config.Job{From: config.FromPullRequest}
	logOnly := config.Job{From: config.FromPullRequest, Returns: []string{config.ReturnLog}}
	files := config.Job{From: config.FromMain, Hosts: []config.JobHost{{Name: fixture.Subdomain}, {Name: fixture.OtherHost}}, Returns: []string{fixture.EncryptedState, fixture.PlanFile}}

	rows := [][]Cell{JobRow(aJob), JobRow(bare), JobRow(logOnly), JobRow(files)}

	want := [][]Cell{
		{{Value: config.FromMain}, {Value: fixture.Feature}, {Value: "1 host"}, {Value: "1 file, log"}},
		{{Value: config.FromPullRequest}, {Value: none}, {Value: none}, {Value: none}},
		{{Value: config.FromPullRequest}, {Value: none}, {Value: none}, {Value: "log"}},
		{{Value: config.FromMain}, {Value: none}, {Value: "2 hosts"}, {Value: "2 files"}},
	}
	// Report rows that differ
	if diff := cmp.Diff(want, rows); diff != "" {
		t.Errorf("JobRow (-want +got):\n%s", diff)
	}
}

// A job's detail sums its policy up: what it runs from where, the hosts it reaches, the hosts its providers come from,
// each secret toward its host once and each key, what it hands back and how it is bounded.
func TestAJobsDetailSumsItsPolicyUp(t *testing.T) {
	asked, _ := walk(t, aHomeWithAJob(), []string{"job"}, []string{"Jobs", fixture.Job}, []string{back})

	got := asked[2].Facts

	want := []Fact{
		{Label: "Runs", Value: "plans and applies from " + config.FromMain},
		{Label: "Hosts", Value: fixture.Subdomain + ":443"},
		{Label: "Providers from", Value: fixture.Host},
		{Label: "Credentials", Value: fixture.Secret + " to " + fixture.Subdomain + " · key " + fixture.AgeKey},
		{Label: "Returns", Value: fixture.EncryptedState + ", " + config.ReturnLog},
		{Label: "Limits", Value: fixture.JobTime + " · 2 CPUs · " + fixture.JobMemory + " · 256 processes"},
	}
	// Require every fact in its order
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("facts (-want +got):\n%s", diff)
	}
}

// Removing a job names it, and once the user takes the removal, ends in o3s job rm.
func TestRemovingAJobPlansItsRemoval(t *testing.T) {
	asked, cmds := walk(t, aHomeWithAJob(), []string{"job"}, []string{"Jobs", fixture.Job}, []string{remove}, []string{yes})

	review := asked[3]

	// Require a removal that names the job
	if review.Action.Verb != "Remove" || !cmp.Equal([]Row{{Label: "Job", Value: fixture.Job}}, review.Rows) {
		t.Errorf("review = %+v", review)
	}
	// Require the one command that takes the job off
	if diff := cmp.Diff([]Command{{Args: []string{"job", "rm", fixture.Job, "--yes"}}}, cmds); diff != "" {
		t.Errorf("commands (-want +got):\n%s", diff)
	}
}

// Adding a job asks its name and its policy, sums the policy up in the review, and ends in o3s job add with the policy on
// stdin.
func TestAddingAJobReviewsItsPolicy(t *testing.T) {
	unnamed := aJob
	unnamed.Name = ""
	policy, _ := json.Marshal(unnamed)
	line := string(policy)

	asked, cmds := walk(t, aHome, []string{"job"}, []string{"Jobs", add}, []string{fixture.OtherJob}, []string{line}, []string{yes})

	review := asked[4]
	want := []Row{
		{Label: "Job", Value: fixture.OtherJob, Edit: "jobName"},
		{Label: "Policy", Value: "plans and applies from " + config.FromMain, State: status.Valid, Edit: "policy"},
		{Label: "Hosts", Value: fixture.Subdomain + ":443"},
		{Label: "Providers from", Value: fixture.Host},
		{Label: "Returns", Value: fixture.EncryptedState + ", " + config.ReturnLog},
	}
	// Require the review to sum the policy up with the hosts it reaches and what it hands back
	if diff := cmp.Diff(want, review.Rows); diff != "" {
		t.Errorf("review rows (-want +got):\n%s", diff)
	}
	// Require the one command that stores the policy under the name
	if diff := cmp.Diff([]Command{{Args: []string{"job", "add", fixture.OtherJob}, Stdin: &line}}, cmds); diff != "" {
		t.Errorf("commands (-want +got):\n%s", diff)
	}
}

// A policy that breaks a rule of a job is turned away as the user types it.
func TestThePolicyCheckTurnsAwayABrokenPolicy(t *testing.T) {
	broken := aJob
	broken.Limits.PIDs = 0
	policy, _ := json.Marshal(broken)

	_, err := checkJobPolicy(string(policy))

	// Require the broken rule named
	if err == nil || !strings.Contains(err.Error(), "limits.pids") {
		t.Errorf("checkJobPolicy = %v, want limits.pids named", err)
	}
}

// A policy that names another job than the one the user named shows as such in the review.
func TestAddingAJobNamesAPolicyForAnotherJob(t *testing.T) {
	policy, _ := json.Marshal(aJob)

	asked, _ := walk(t, aHome, []string{"job"}, []string{"Jobs", add}, []string{fixture.OtherJob}, []string{string(policy)}, []string{back})

	row := asked[4].Rows[1]
	// Require the policy's row to name the job the policy names
	if !strings.Contains(row.Value, fixture.Job) || row.Edit != "policy" {
		t.Errorf("policy row = %+v, want %s named", row, fixture.Job)
	}
}
