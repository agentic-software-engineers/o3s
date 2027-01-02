package menu

import (
	"fmt"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// JobHeader labels a job's row, piped and in the job view.
var JobHeader = []string{"NAME", "FROM", "FEATURES", "HOSTS", "RETURNS"}

// JobRow is how a job shows in a row, piped or in the job view: the ref it runs from, its features, how many hosts it
// reaches and what it hands back, counted so the row fits a small terminal.
func JobRow(j config.Job) []Cell {
	hosts := none
	// Count the hosts a job reaches
	if len(j.Hosts) > 0 {
		hosts = words.Count(len(j.Hosts), "host", "hosts")
	}
	return []Cell{
		{Value: j.From},
		{Value: words.Or(strings.Join(j.Features, ", "), none)},
		{Value: hosts},
		{Value: returned(j.Returns)},
	}
}

// returned counts the files a job hands back and names its log beside them, each return named once.
func returned(returns []string) string {
	logged := slices.Contains(returns, config.ReturnLog)
	var parts []string
	// Count the files among the returns, the log aside
	if files := len(slices.DeleteFunc(slices.Clone(returns), func(r string) bool { return r == config.ReturnLog })); files > 0 {
		parts = append(parts, words.Count(files, "file", "files"))
	}
	// Name the log a job hands back
	if logged {
		parts = append(parts, config.ReturnLog)
	}
	return listed(parts, ", ")
}

// jobsTab names the tab of the jobs.
const jobsTab = "Jobs"

// jobView shows the jobs the cage may ask the host to run.
func jobView(h Home) Question {
	t := Tab{Name: jobsTab, About: "Work the host runs for the cage once you approve it. Keys stay on the host.", Header: JobHeader, Options: []Option{{Value: add, Label: "+ Add a job…"}}}
	// Show every job with its ref, features, hosts and returns
	for _, j := range h.Jobs {
		t.Options = append(t.Options, Option{Value: j.Name, Columns: JobRow(j)})
	}
	return Question{Key: "view", Kind: View, Title: "Which job?", Role: "Job", Tabs: []Tab{t}}
}

// jobDialog shows a job's whole policy and asks whether to remove it, starting at the job view.
func jobDialog(h Home, a Answers) (Question, bool) {
	// Show the view first
	if !a.has("view") {
		return jobView(h), false
	}
	_, picked := view(a)
	// End an empty pick
	if len(picked) == 0 {
		return Question{}, true
	}
	// Ask the new job's name and its policy, then review the whole policy
	if picked[0] == add {
		return jobAddDialog(a)
	}
	name := picked[0]
	j, ok := (&config.Config{Jobs: h.Jobs}).FindJob(name)
	// End at a job the home no longer holds
	if !ok {
		return Question{}, true
	}
	// Show the job's policy and what the user can do with it
	if !a.has("action") {
		return detail(jobFacts(j), Option{Value: remove, Label: "Remove"}), false
	}
	// Review the removal the user chose
	if a.get("action") == remove {
		return ask(a, removal("Remove "+name+"?", "The cage can no longer ask the host to run it.", []Row{{Label: "Job", Value: name}}, "removes the policy", ""))
	}
	return Question{}, true
}

// jobAddDialog asks a new job's name and its policy as JSON, then reviews the whole policy.
func jobAddDialog(a Answers) (Question, bool) {
	// Ask the name first
	if !a.has("jobName") {
		return Question{Key: "jobName", Kind: Input, Title: "What is the job called?", Role: "New job", Names: true, About: "Lowercase words joined by dashes, the name the cage asks for the job by.", Example: "apply-example", Check: checkJobName}, false
	}
	// Ask the policy
	if !a.has("policy") {
		return Question{Key: "policy", Kind: Input, Title: "What is the job's policy?", Role: "Policy", About: "The job's policy as JSON on one line, as o3s job add reads it.", Example: `{"from": "main", "approve": ["policy", "plan"], "plan": […], …}`, Check: checkJobPolicy}, false
	}
	name := strings.TrimSpace(a.get("jobName"))
	rows := []Row{{Label: "Job", Value: name, Edit: "jobName"}}
	j, err := policyOf(a.get("policy"))
	// Name a policy that names another job than the one the user named
	if err == nil && j.Name != "" && j.Name != name {
		err = fmt.Errorf("the policy names the job %s", j.Name)
	}
	// Sum the policy up where it reads, and name what breaks where it fails to
	if err == nil {
		rows = append(rows,
			Row{Label: "Policy", Value: policySummary(j), State: status.Valid, Edit: "policy"},
			Row{Label: "Hosts", Value: listed(jobHostTexts(j.Hosts), ", ")},
			Row{Label: "Providers from", Value: listed(j.Providers, ", ")},
			Row{Label: "Returns", Value: listed(j.Returns, ", ")},
		)
	} else {
		rows = append(rows, Row{Label: "Policy", Value: err.Error(), State: status.Invalid, Edit: "policy"})
	}
	return ask(a, review("Add "+name+"?", "The cage may ask the host to run it, and every run waits for your approval.", rows, Action{Verb: "Add", Note: "stores the policy"}))
}

// checkJobName reads a job's name.
func checkJobName(line string) (string, error) {
	name := strings.TrimSpace(line)
	// Name a name the settings would turn away
	if !config.IsJobName(name) {
		return "", fmt.Errorf("%q is not lowercase words joined by dashes", name)
	}
	return "reads as the job " + name, nil
}

// checkJobPolicy reads a job's policy and holds it to the rules of a job.
func checkJobPolicy(line string) (string, error) {
	j, err := policyOf(line)
	// Name a policy that fails to read or breaks a rule
	if err != nil {
		return "", err
	}
	return policySummary(j), nil
}

// policySummary says in a few words where a job runs from and what it runs.
func policySummary(j config.Job) string {
	// Say a job that applies its plan
	if len(j.Apply) > 0 {
		return fmt.Sprintf("plans and applies from %s", j.From)
	}
	return fmt.Sprintf("plans from %s", j.From)
}

// policyOf reads a job's policy as JSON and holds it to the rules of a job, under a stand-in name where it names none.
func policyOf(line string) (config.Job, error) {
	j, err := config.ReadJob(strings.NewReader(line))
	// Hand back a policy that fails to read
	if err != nil {
		return config.Job{}, err
	}
	held := j
	// Hold a policy without a name under a stand-in one
	if held.Name == "" {
		held.Name = "job"
	}
	_, err = (&config.Config{}).SetJob(held)
	return j, err
}

// jobPlan builds the command the job view's dialogs lead to.
func jobPlan(a Answers) []Command {
	_, picked := view(a)
	// Leave everything as it was where the pick is empty or the user steps back
	if len(picked) == 0 || a.get("action") == back {
		return nil
	}
	// Store the new job's policy once the user takes the review
	if picked[0] == add {
		// Leave everything as it was where the user steps back
		if !confirmed(a) {
			return nil
		}
		policy := a.get("policy")
		return []Command{{Args: []string{"job", "add", strings.TrimSpace(a.get("jobName"))}, Stdin: &policy}}
	}
	// Leave everything as it was where the user leaves the removal
	if a.get("action") != remove || !removes(a, "") {
		return nil
	}
	return []Command{{Args: []string{"job", "rm", picked[0], "--yes"}}}
}

// jobFacts sum a job's policy up in a few lines: what it runs from where, the hosts it reaches, the hosts its providers
// come from, the credentials it uses, what it hands back and how it is bounded.
func jobFacts(j config.Job) []Fact {
	l := j.Limits
	cpus := fmt.Sprintf("%d CPUs", l.CPUs)
	// Speak of one processor alone
	if l.CPUs == 1 {
		cpus = "1 CPU"
	}
	return []Fact{
		{Label: "Runs", Value: policySummary(j)},
		{Label: "Hosts", Value: listed(jobHostTexts(j.Hosts), ", ")},
		{Label: "Providers from", Value: listed(j.Providers, ", ")},
		{Label: "Credentials", Value: listed(credentialTexts(j), " · ")},
		{Label: "Returns", Value: listed(j.Returns, ", ")},
		{Label: "Limits", Value: fmt.Sprintf("%s · %s · %s · %d processes", l.Time, cpus, l.Memory, l.PIDs)},
	}
}

// listed joins a list with the separator, and names an empty one as none.
func listed(list []string, sep string) string {
	return words.Or(strings.Join(list, sep), none)
}

// jobHostTexts names each host with its ports.
func jobHostTexts(hosts []config.JobHost) []string {
	out := make([]string, len(hosts))
	// Name every host
	for i, h := range hosts {
		out[i] = h.Name + ":" + config.JoinPorts(h.Ports)
	}
	return out
}

// credentialTexts names each secret with the host it goes to, once however many phases bind it, then each key, which
// stays on the host.
func credentialTexts(j config.Job) []string {
	var out []string
	// Name every secret toward its host once
	for _, sec := range j.Secrets {
		text := sec.Name + " to " + sec.Host
		// Keep a secret bound in several phases to one entry
		if !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	// Name every key by its name
	for _, k := range j.Keys {
		out = append(out, "key "+k.Name)
	}
	return out
}
