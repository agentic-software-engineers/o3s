package menu

import (
	"fmt"
	"slices"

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
		tabs = append(tabs, routed(hostsTab, firewallView(h, nil).Tabs[0]))
	}
	secrets := routed(secretsTab, secretTab(h))
	// Offer the keys one key away inside a home
	if h.Exists {
		secrets.Keys = append(secrets.Keys, homeKeys[secretsTab]...)
	}
	tabs = append(tabs, secrets)
	// Show the tools the cage installs, with Discover, the stores and the jobs one key away
	if works(h, "feature") {
		tools := routed(toolsTab, featureView(h, nil).Tabs[0])
		tools.Keys = append(tools.Keys, homeKeys[toolsTab]...)
		tabs = append(tabs, tools)
	}
	// Show the projects in the workspace
	if works(h, "project") {
		tabs = append(tabs, routed(projectsTab, projectView(h).Tabs[0]))
	}
	// Show what waits for the user's answer, with the names the firewall refused one key away
	if works(h, "approval") {
		activity := routed(activityTab, approvalView(h).Tabs[0])
		activity.Keys = append(activity.Keys, homeKeys[activityTab]...)
		tabs = append(tabs, activity)
	}
	return Question{Key: "do", Kind: View, Title: "What now?", Role: "Opener", Tabs: tabs}
}

// homeRoutes name the group and the group's tab each home tab stands for.
var homeRoutes = map[string]Route{
	activityTab: {Group: "approval", Tab: queueTab},
	hostsTab:    {Group: "firewall", Tab: "Allowed"},
	projectsTab: {Group: "project", Tab: "Projects"},
	secretsTab:  {Group: credential, Tab: secretsTab},
	toolsTab:    {Group: "feature", Tab: installedTab},
}

// homeKeys are the keys each home tab holds beside its group's own, each leading to another group's view or tab.
var homeKeys = map[string][]Key{
	activityTab: {{Key: "b", Help: "blocked", Value: "+blocked", Route: Route{Group: "firewall", Tab: blockedName}}},
	secretsTab:  {{Key: "k", Help: "keys", Value: "+keys", Route: Route{Group: credential, Tab: keysTab}}},
	toolsTab: {
		{Key: "d", Help: "discover", Value: "+discover", Route: Route{Group: "feature", Tab: discoverTab}},
		{Key: "s", Help: "stores", Value: "+stores", Route: Route{Group: "feature", Tab: storesTab}},
		{Key: "j", Help: "jobs", Value: "+jobs", Route: Route{Group: "job"}},
	},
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

// routed is a group's tab under the home view's name for it, holding the route to the group's tab, each row showing
// as it shows in the group's view, so the pick leads into the group's own dialog.
func routed(name string, t Tab) Tab {
	out := t
	out.Name, out.Route = name, homeRoutes[name]
	out.Options = slices.Clone(t.Options)
	// Show every row as it shows in the group's view
	for i := range out.Options {
		out.Options[i].Label = out.Options[i].Shown()
	}
	return out
}

// route reads a pick in the home view as the answers of the group it leads into: the group, and the pick in the
// group's view or the tab the view opens at, followed by the answers the dialog took since. A row of the home tab
// names its group, and answers that name the group themselves, as a command line opens the menu at one, stay as
// they are.
func route(a Answers) Answers {
	// Keep answers that name a group, or await the pick
	if len(a) == 0 || a[0].Key != "do" || len(a[0].Values) < 2 {
		return a
	}
	tab, picked := a[0].Values[0], a[0].Values[1:]
	// Open the group's view at the tab a key of the home tab leads to, or the group's own question
	if i := slices.IndexFunc(homeKeys[tab], func(k Key) bool { return k.Value == picked[0] }); i >= 0 {
		to := homeKeys[tab][i].Route
		out := Answers{{Key: "do", Values: []string{to.Group}}}
		// Name the tab where the key leads to one
		if to.Tab != "" {
			out = out.With("tab", []string{to.Tab})
		}
		return append(out, a[1:]...)
	}
	to, ok := homeRoutes[tab]
	// Lead a row of the home tab into its group
	if !ok {
		return append(Answers{{Key: "do", Values: picked[:1]}}, a[1:]...)
	}
	view := append([]string{to.Tab}, picked...)
	return append(Answers{{Key: "do", Values: []string{to.Group}}}.With("view", view), a[1:]...)
}
