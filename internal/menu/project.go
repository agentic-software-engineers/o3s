package menu

import (
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// create is the value the project view's create row answers with.
const create = "+create"

// projectView shows the projects the workspace lists.
func projectView(h Home) Question {
	t := Tab{Name: projectsTab, About: "Repositories in the workspace, cloned into projects/<host>/<owner>/<name>.", Header: []string{"NAME", "HOST"}, Options: []Option{{Value: add, Label: "+ Add a project…"}, {Value: create, Label: "+ Create a project…"}}}
	// Show every project by its name with its host
	for _, p := range h.Projects {
		r, err := project.Parse(p)
		// Show a project o3s fails to read by its path alone
		if err != nil {
			t.Options = append(t.Options, Option{Value: p})
			continue
		}
		t.Options = append(t.Options, Option{Value: p, Label: r.FullName(), Columns: []Cell{{Value: r.Host}}})
	}
	return Question{Key: "view", Kind: View, Title: "Which project?", Role: "Project", Tabs: []Tab{t}}
}

// projectDialog asks what cloning, creating or removing projects needs, starting at the project view.
func projectDialog(h Home, a Answers) (Question, bool) {
	// Show the view first
	if !a.has("view") {
		return projectView(h), false
	}
	_, picked := view(a)
	// Follow what the user picked
	switch {
	case len(picked) == 0:
		return Question{}, true
	case picked[0] == add && !a.has("repos"):
		return Question{Key: "repos", Kind: Input, Title: "Which repositories?", Role: "New project", About: "owner/repo, host/owner/repo or a git URL. Several, separated by spaces.", Example: "example/app  git.example/example/app", Check: checkRepos}, false
	case picked[0] == add:
		return ask(a, addReview(h, a))
	case picked[0] == create && !a.has("repos"):
		return Question{Key: "repos", Kind: Input, Title: "What is the new repository called?", Role: "New repository", About: "owner/repo or host/owner/repo for the new repository, which starts without commits.", Example: "example/app", Check: checkRepos}, false
	case picked[0] == create:
		repo := strings.TrimSpace(a.get("repos"))
		return ask(a, review("Create "+repo+"?", "o3s creates the repository on its host, without commits, and clones it into the workspace.", []Row{{Label: "Repository", Value: repo, Edit: "repos"}}, Action{Verb: "Create", Note: "creates the repository"}))
	}
	// Ask what to do with the project
	if !a.has("action") {
		return detail([]Fact{{Label: "Path", Value: project.Dir + "/" + picked[0]}}, Option{Value: remove, Label: "Remove"}), false
	}
	// Name the folder that goes, and ask for the name typed back before anything is deleted
	if a.get("action") == remove {
		return ask(a, projectRemoval(picked[0]))
	}
	return Question{}, true
}

// projectRemoval names the project and the folder that goes. The folder holds every uncommitted change, so the
// removal asks for the project's name typed back, the name its plan takes it on.
func projectRemoval(p string) Question {
	rows := []Row{{Label: "Project", Value: fullName(p)}, {Label: "Folder", Value: project.Dir + "/" + p}}
	return removal("Remove "+fullName(p)+"?", "o3s deletes the folder with every uncommitted change, and removes the project from the workspace.", rows, "deletes the folder", fullName(p))
}

// addReview shows the repositories to clone, and the hosts the firewall opens first where it blocks a clone.
func addReview(h Home, a Answers) Question {
	repos := strings.Fields(a.get("repos"))
	label, about := "Repository", "o3s clones the repository into the workspace."
	// Speak of several repositories
	if len(repos) > 1 {
		label, about = "Repositories", "o3s clones the repositories into the workspace."
	}
	rows := []Row{{Label: label, Value: strings.Join(repos, ", "), Edit: "repos"}}
	// Name every host the firewall opens, with the ports it keeps
	for _, o := range opening(h, a, add) {
		rows = append(rows, Row{Label: "Opens", Value: o.host + ":" + o.ports})
	}
	// Name every host a clone over SSH goes to that no key the home binds logs in to
	for _, host := range unkeyed(h, repos) {
		rows = append(rows, Row{Label: "Key", Value: "no key bound for " + host + ", bind one in Keys"})
	}
	return review("Add "+words.JoinAnd(repos)+"?", about, rows, Action{Verb: "Add", Note: "clones into the workspace"})
}

// unkeyed lists the hosts that clones over SSH go to and no key the home binds logs in to, in the order the user named
// them.
func unkeyed(h Home, repos []string) []string {
	var out []string
	// Look at every repository cloned over SSH
	for _, arg := range repos {
		r, err := project.Parse(arg)
		// Pass over a repository cloned another way, one o3s fails to read, or a host named already
		if err != nil || !r.SSH || slices.Contains(out, r.Host) {
			continue
		}
		// Name a host no bound key logs in to
		if !slices.ContainsFunc(h.Keys, func(k BoundKey) bool { return k.Reaches(r.User, r.Host, r.Port) }) {
			out = append(out, r.Host)
		}
	}
	return out
}

// open is a host the firewall opens for a clone, with the ports it keeps open and whether the allowlist holds it.
type open struct {
	host, ports string
	known       bool
}

// opening lists the hosts the firewall blocks for the projects the user clones, each with the ports it already opens
// beside the one the clone needs, since a change of ports replaces them, and an empty list for a new project, which
// starts empty.
func opening(h Home, a Answers, picked string) []open {
	// Leave the firewall as it is for a project the user creates
	if picked != add {
		return nil
	}
	c := config.Config{Hosts: h.Hosts}
	needs := map[string][]int{}
	var order []string
	// Note every host and port a clone needs that the firewall blocks
	for arg := range strings.FieldsSeq(a.get("repos")) {
		r, err := project.Parse(arg)
		// Pass over a repository the firewall lets through, or one o3s fails to read
		if err != nil || c.Allows(config.Run, r.Host, r.Port) {
			continue
		}
		// Keep the hosts in the order the user named them
		if _, seen := needs[r.Host]; !seen {
			order = append(order, r.Host)
		}
		needs[r.Host] = append(needs[r.Host], r.Port)
	}
	out := make([]open, len(order))
	// Join every host's ports with the ones it opens already
	for i, host := range order {
		current, known := c.Find(host)
		ports := append(slices.Clone(current.Ports), needs[host]...)
		slices.Sort(ports)
		out[i] = open{host: host, ports: config.JoinPorts(slices.Compact(ports)), known: known}
	}
	return out
}

// projectPlan builds the commands the project view's dialogs lead to.
func projectPlan(h Home, a Answers) []Command {
	_, picked := view(a)
	// Go back to the view where the pick is empty or the user stepped back
	if len(picked) == 0 || a.get("action") == back {
		return nil
	}
	// Clone or create the repositories the user typed
	if picked[0] == add || picked[0] == create {
		verb := "add"
		// Create a new repository where the user asked for one
		if picked[0] == create {
			verb = "create"
		}
		// Leave everything as it was where the user steps back
		if !confirmed(a) {
			return nil
		}
		var cmds []Command
		// Open the firewall first for every host a clone needs and it blocks
		for _, o := range opening(h, a, picked[0]) {
			cmds = append(cmds, Command{Args: []string{"firewall", "add", o.host, "--port", o.ports, "--yes"}})
		}
		return append(cmds, Command{Args: append([]string{"project", verb}, strings.Fields(a.get("repos"))...)})
	}
	// Leave the project where the user steps back or types another name back
	if !removes(a, fullName(picked[0])) {
		return nil
	}
	return []Command{{Args: []string{"project", "rm", picked[0], "--yes"}}}
}

// fullName reads the owner/name of a project, or its path where o3s fails to read it.
func fullName(p string) string {
	r, err := project.Parse(p)
	// Take the path of a project o3s fails to read
	if err != nil {
		return p
	}
	return r.FullName()
}
