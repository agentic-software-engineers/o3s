package menu

import (
	"fmt"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// The home view's tabs, each a part of the home one key away.
const (
	homeTab     = "Home"
	hostsTab    = "Hosts"
	toolsTab    = "Tools"
	projectsTab = "Projects"
	activityTab = "Activity"
)

// homeView shows the home in tabs: the home at a glance, then the hosts, the secrets, the tools, the projects and the
// activity, each tab holding the rows of the group it stands for and present where that group works. Outside a home
// it shows the way to make one and the secrets.
func homeView(h Home) Question {
	tabs := []Tab{glance(h)}
	// Show the hosts the cage reaches
	if works(h, "firewall") {
		tabs = append(tabs, routed("firewall", hostsTab, firewallView(h, nil).Tabs[0]))
	}
	secrets := routed(credential, secretsTab, secretTab(h))
	// Offer the keys one key away inside a home
	if h.Exists {
		secrets.Keys = append(secrets.Keys, Key{Key: "k", Help: "keys", Value: via(credential, keysTab, "")})
	}
	tabs = append(tabs, secrets)
	// Show the tools the cage installs, with Discover, the stores and the jobs one key away
	if works(h, "feature") {
		tools := routed("feature", toolsTab, featureView(h, nil).Tabs[0])
		tools.Keys = append(tools.Keys,
			Key{Key: "d", Help: "discover", Value: via("feature", discoverTab, "")},
			Key{Key: "s", Help: "stores", Value: via("feature", storesTab, "")},
			Key{Key: "j", Help: "jobs", Value: via("job", "", "")})
		tabs = append(tabs, tools)
	}
	// Show the projects in the workspace
	if works(h, "project") {
		tabs = append(tabs, routed("project", projectsTab, projectView(h).Tabs[0]))
	}
	// Show what waits for the user's answer, with the names the firewall refused one key away
	if works(h, "approval") {
		activity := routed("approval", activityTab, approvalView(h).Tabs[0])
		activity.Keys = append(activity.Keys, Key{Key: "b", Help: "blocked", Value: via("firewall", blockedName, "")})
		tabs = append(tabs, activity)
	}
	return Question{Key: "do", Kind: View, Title: "What now?", Role: "Opener", Tabs: tabs}
}

// glance is the home at a glance: where the stack stands and how it starts, then what waits for the user, the cage
// and the update, or outside a home the way to make one.
func glance(h Home) Tab {
	t := Tab{Name: homeTab, About: "The home at a glance, and what waits for you."}
	// Show where the stack stands and how it starts where the cage works here
	if works(h, "cage") {
		t.Facts = cageFacts(h)
	}
	// Offer to make a home outside one
	if works(h, "init") {
		t.About = "No home here yet."
		t.Options = append(t.Options, Option{Value: "init", Label: "Make a home", Columns: []Cell{{Value: "this folder"}}})
	}
	// Name what waits for the user's answer, leading to the queue
	if n := waiting(h.Approvals); n > 0 && works(h, "approval") {
		t.Options = append(t.Options, Option{Value: "approval", Label: fmt.Sprintf("%d wait for your answer", n), Columns: []Cell{{Value: "on " + activityTab}}})
	}
	// Offer the cage where it works here
	if works(h, "cage") {
		t.Options = append(t.Options, Option{Value: "cage", Label: "The cage", Columns: []Cell{{Value: "open, start, stop"}}})
	}
	// Offer the update inside a home
	if works(h, "update") {
		t.Options = append(t.Options, Option{Value: "update", Label: "Update", Columns: []Cell{{Value: "the cli, the stack and the features"}}})
	}
	return t
}

// waiting counts the entries that wait for the user's answer.
func waiting(entries []approval.Entry) int {
	n := 0
	// Count every entry that waits
	for _, e := range entries {
		// Count an entry whose state waits on the user
		if e.State == status.Pending {
			n++
		}
	}
	return n
}

// routed is a group's tab under the home view's name for it, each row and key carrying the group and the tab it came
// from, so the pick leads into the group's own dialog.
func routed(group, name string, t Tab) Tab {
	out := t
	out.Name = name
	out.Options = slices.Clone(t.Options)
	// Carry the group and the tab on every row, each showing as it shows in the group's view
	for i := range out.Options {
		out.Options[i].Label = out.Options[i].Shown()
		out.Options[i].Value = via(group, t.Name, out.Options[i].Value)
	}
	out.Marked = make([]string, len(t.Marked))
	// Carry the group and the tab on every row marked from the start
	for i, m := range t.Marked {
		out.Marked[i] = via(group, t.Name, m)
	}
	out.Keys = slices.Clone(t.Keys)
	// Carry the group and the tab on every key
	for i := range out.Keys {
		out.Keys[i].Value = via(group, t.Name, out.Keys[i].Value)
	}
	return out
}

// routeMark separates the group, the tab and the value a home view's row carries.
const routeMark = "\x1f"

// via is the value a home view's row answers with: the group it leads into, the group's tab, and the row's own value,
// an empty tab leading to the group's own question and an empty value to the group's view at the tab.
func via(group, tab, value string) string {
	return strings.Join([]string{group, tab, value}, routeMark)
}

// route reads a pick in the home view as the answers of the group it leads into: the group, and the pick in the
// group's view or the tab the view opens at, followed by the answers the dialog took since. Answers that name the
// group themselves, as a command line opens the menu at one, stay as they are.
func route(a Answers) Answers {
	// Keep answers that name a group, or await the pick
	if len(a) == 0 || a[0].Key != "do" || len(a[0].Values) < 2 {
		return a
	}
	picked := a[0].Values[1:]
	first := picked[0]
	// Read the group and the tab from the row a new order names
	if first == Order && len(picked) > 1 {
		first = picked[1]
	}
	parts := strings.Split(first, routeMark)
	// Lead a row of the home tab into its group
	if len(parts) != 3 {
		return append(Answers{{Key: "do", Values: []string{first}}}, a[1:]...)
	}
	group, tab := parts[0], parts[1]
	out := Answers{{Key: "do", Values: []string{group}}}
	// Open the group's view at the tab, or its own question, where the key names no row
	if parts[2] == "" {
		// Open the group's view at the tab the key names
		if tab != "" {
			out = out.With("tab", []string{tab})
		}
		return append(out, a[1:]...)
	}
	values := []string{tab}
	// Take every value back from the group and the tab it carries
	for _, v := range picked {
		values = append(values, v[strings.LastIndex(v, routeMark)+1:])
	}
	return append(out.With("view", values), a[1:]...)
}
