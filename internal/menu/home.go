package menu

import (
	"fmt"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/words"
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
	secrets := kinds(h)
	// Offer the keys one key away inside a home
	if h.Exists {
		secrets.Keys = append(secrets.Keys, homeKeys[secretsTab]...)
	}
	tabs = append(tabs, secrets)
	// Show the tools the cage installs, with Discover, the stores and the jobs one key away
	if works(h, "feature") {
		tools := routed(toolsTab, featureView(h, nil).Tabs[0])
		tools.Keys = append(tools.Keys, homeKeys[toolsTab]...)
		// Hold the jobs below the features where the home takes jobs
		if works(h, "job") {
			tools = besides(tools, jobView(h).Tabs[0])
		}
		// Name the jobs beside the features where the tab holds them
		if len(tools.Groups) > 0 {
			tools.About = "Features in the order every rebuild installs them, m to reorder, and the jobs the host runs."
		}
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
		// Hold the names the firewall refused below the approvals where the firewall works
		if works(h, "firewall") {
			activity = besides(activity, blockedTab(h))
		}
		// Name the refused names beside the approvals where the tab holds them
		if len(activity.Groups) > 0 {
			activity.About = "What the cage waits for you to allow or deny, and the names the firewall refused."
		}
		tabs = append(tabs, activity)
	}
	return Question{Key: "do", Kind: View, Title: "What now?", Role: "Opener", Tabs: tabs}
}

// homeRoutes name the group and the group's tab each home tab stands for.
var homeRoutes = map[string]Route{
	activityTab: {Group: "approval", Tab: queueTab},
	hostsTab:    {Group: "firewall", Tab: allowedTab},
	projectsTab: {Group: "project", Tab: projectsTab},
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

// homeRows are the tabs of other groups whose rows a home tab holds beside its own, each row answering with the tab's
// name before its value, so a pick leads into that group's view.
var homeRows = map[string][]Route{
	activityTab: {{Group: "firewall", Tab: blockedName}},
	secretsTab:  {{Group: credential, Tab: keysTab}},
	toolsTab:    {{Group: "job", Tab: jobsTab}},
}

// aside is the value a row of another group's tab answers with on a home tab: the tab's name, then the row's value.
func aside(tab, value string) string {
	return tab + "/" + value
}

// besides holds the rows of another group's tab below a home tab's own rows, as a group under that tab's name with
// its column labels, each row answering with the tab's name before its value. The actions of that tab stay in its
// own view, and a tab without rows adds no group.
func besides(t, other Tab) Tab {
	var rows []Option
	// Take every row that names something, leaving out the actions
	for _, o := range other.Options {
		// Take a row with columns
		if len(o.Columns) > 0 {
			o.Label, o.Value, o.Group = o.Shown(), aside(other.Name, o.Value), other.Name
			rows = append(rows, o)
		}
	}
	// Leave a tab without rows out
	if len(rows) == 0 {
		return t
	}
	t.Groups = append(slices.Clone(t.Groups), Group{Name: other.Name, Header: other.Header})
	t.Options = append(t.Options, rows...)
	return t
}

// KindHeader labels the rows of the secrets tab, each value the proxy or the agent holds by its kind.
var KindHeader = []string{"NAME", "KIND", "STATE", "HOSTS", "ENDS"}

// kinds is the home's secrets tab: the secrets, the sign-ins and the keys in one list, each row naming its kind, its
// state and the hosts it serves, and a secret's row when it ends, a key's row leading into the key's own detail.
func kinds(h Home) Tab {
	t := routed(secretsTab, secretTab(h))
	t.About, t.Header = "Secrets, sign-ins and keys. The cage never sees them.", KindHeader
	// Name every row's kind before its state and its hosts
	for i, o := range t.Options {
		// Name the kind of a secret or a sign-in, leaving the actions as they are
		if len(o.Columns) > 0 {
			kind := "secret"
			// Name a sign-in, which holds no value, by its own kind
			if _, ok := h.signIn(o.Value); ok {
				kind = "sign-in"
			}
			t.Options[i].Columns = append([]Cell{{Value: kind}}, o.Columns...)
		}
	}
	// Show every key the home holds by its kind, its state and the hosts it logs in to
	for _, k := range h.Keys {
		t.Options = append(t.Options, Option{Value: aside(keysTab, k.Name), Label: k.Name, Columns: []Cell{
			{Value: string(k.Kind) + " key"},
			{State: keyState(k)},
			{Value: words.Or(strings.Join(k.Destinations, ", "), none)},
		}})
	}
	return t
}

// keyState is whether a key is at hand: an SSH key as its agent holds it, an age key ready where this machine holds it.
func keyState(k BoundKey) status.Word {
	c := agentCell(k)
	// Name an age key this machine holds ready, as its recipient shows
	if c.State == "" {
		return status.Ready
	}
	return c.State
}

// glance is the home at a glance: where the stack stands and how it starts, then what waits for the user, the cage
// and the update, or outside a home the way to make one, and below them what the cage can do.
func glance(h Home) Tab {
	t := Tab{Name: homeTab, About: "The home at a glance, what waits for you, and what the cage can do."}
	// Show where the stack stands and how it starts where the cage works here
	if works(h, "cage") {
		t.Facts = cageFacts(h)
		// Name the cage's size where it is known
		if h.Size != "" {
			t.Facts = append(t.Facts, Fact{Label: "Size", Value: h.Size})
		}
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
		t.Options = append(t.Options, Option{Value: "update", Label: "Update", Columns: []Cell{{Value: updating(h)}}})
	}
	return overview(t, h)
}

// updating is what the update row names: the cli's newer version once the check for it is in, and what an update
// covers while it is on its way or the cli is current.
func updating(h Home) string {
	// Name the cli's newer version where the check found one
	if h.Lookup != nil {
		// Take a newer version the check is in with
		if u, ok := h.Lookup.Release(); ok && u.Change != "" {
			return u.Name + " " + u.Change
		}
	}
	return "the cli, the stack and the features"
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

// routed is a group's tab under the home view's name for it, each row showing as it shows in the group's view, so the
// pick leads into the group's own dialog.
func routed(name string, t Tab) Tab {
	out := t
	out.Name = name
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
	// Lead a row another group's tab holds into that group's view
	for _, r := range homeRows[tab] {
		// Take the row's value after its tab's name
		if v, ok := strings.CutPrefix(picked[0], aside(r.Tab, "")); ok {
			view := append([]string{r.Tab, v}, picked[1:]...)
			return append(Answers{{Key: "do", Values: []string{r.Group}}}.With("view", view), a[1:]...)
		}
	}
	to, ok := homeRoutes[tab]
	// Lead a row of the home tab into its group
	if !ok {
		return append(Answers{{Key: "do", Values: picked[:1]}}, a[1:]...)
	}
	view := append([]string{to.Tab}, picked...)
	return append(Answers{{Key: "do", Values: []string{to.Group}}}.With("view", view), a[1:]...)
}
