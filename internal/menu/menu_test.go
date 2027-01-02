package menu

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// Ports as a dialog takes them, the one a host opens by default and both a host may open.
var (
	port      = strconv.Itoa(fixture.Port)
	bothPorts = strconv.Itoa(fixture.OtherPort) + "," + port
)

// aHome is a home that allows a host the user added, a host with a secret, an expired host and one a feature needs,
// knows two secrets, offers one store and lists one project.
var aHome = Home{
	Dir:    fixture.HomeDir,
	Exists: true,
	Now:    fixture.Now,
	Hosts: []config.Host{
		{Name: fixture.Host, Ports: []int{fixture.OtherPort, fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
		{Name: fixture.Subdomain, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header", "body"}}}, NeededBy: config.NeededBy{Run: []string{"user"}}},
		{Name: fixture.ThirdHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}, Expires: fixture.LongAgoText},
		{Name: fixture.OtherHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{fixture.Store + "/" + fixture.Feature, "user"}}},
	},
	Secrets:  []Secret{{Name: fixture.Secret, Set: false}, {Name: fixture.OtherSecret, Set: true}},
	Stores:   []string{fixture.Store},
	Projects: []string{"github.com/" + fixture.Repo},
	Stack:    []Fact{{Label: "Cage", State: status.Running}},
	Lookup:   fakeLookup{},
}

// walk answers each question the core asks in turn and hands back what it asked and the commands it ends in.
func walk(t *testing.T, h Home, answers ...[]string) ([]Question, []Command) {
	t.Helper()
	var a Answers
	var asked []Question
	// Answer every question until the dialog ends
	for {
		q, done := next(h, a)
		// End the walk once the dialog is done asking
		if done {
			return asked, plan(h, a)
		}
		// Stop when the dialog asks more than the test answers
		if len(asked) == len(answers) {
			t.Fatalf("walk: asked %q beyond the %d answers", q.Title, len(answers))
		}
		a = a.With(q.Key, answers[len(asked)])
		asked = append(asked, q)
	}
}

// keys lists the key of each question asked.
func keys(qs []Question) []string {
	out := make([]string, len(qs))
	// Take every question's key
	for i, q := range qs {
		out[i] = q.Key
	}
	return out
}

// dialogs are walks through a dialog with the questions they ask and the commands they end in.
type dialogs []struct {
	name    string
	answers [][]string
	keys    []string
	want    []Command
}

// check walks every dialog and reports the questions and the commands that differ.
func (ds dialogs) check(t *testing.T, h Home) {
	t.Helper()
	// Walk every dialog
	for _, d := range ds {
		asked, cmds := walk(t, h, d.answers...)

		// Report questions that differ
		if diff := cmp.Diff(d.keys, keys(asked)); diff != "" {
			t.Errorf("%s: questions (-want +got):\n%s", d.name, diff)
		}
		// Report commands that differ
		if diff := cmp.Diff(d.want, cmds); diff != "" {
			t.Errorf("%s: commands (-want +got):\n%s", d.name, diff)
		}
	}
}

// A home shows its parts in tabs: the home at a glance, the hosts, the secrets, the tools, the projects and the
// activity.
func TestTheHomeShowsItsPartsInTabs(t *testing.T) {
	q, _ := Next(aHome, nil)

	want := []string{homeTab, hostsTab, secretsTab, toolsTab, projectsTab, activityTab}
	// Require the home's view with every part on its tab
	if got := tabNames(q); q.Kind != View || q.Key != "do" || !cmp.Equal(want, got) {
		t.Errorf("home = %v with tabs %v, want a view with %v", q.Kind, got, want)
	}
}

// The home tab shows where the stack stands above the cage and the update, each leading into its own dialog.
func TestTheHomeTabShowsTheStackAboveTheCageAndTheUpdate(t *testing.T) {
	q, _ := Next(aHome, nil)

	glanced := q.Tabs[0]
	// Require the stack's facts and the rows in their order
	if !cmp.Equal(aHome.Stack, glanced.Facts) || !cmp.Equal([]string{"cage", "update"}, optionValues(glanced.Options)) {
		t.Errorf("Home = facts %v, rows %v, want %v, cage and update", glanced.Facts, optionValues(glanced.Options), aHome.Stack)
	}
}

// The home tab names the cage's size below the stack's facts.
func TestTheHomeTabNamesTheSizeBelowTheStack(t *testing.T) {
	sized := strconv.Itoa(fixture.VMSetCPUs) + " CPUs · " + fixture.VMSetMemory
	h := aHome
	h.Size = sized

	q, _ := Next(h, nil)

	want := append(slices.Clone(aHome.Stack), Fact{Label: "Size", Value: sized})
	// Require the size after the stack's facts
	if diff := cmp.Diff(want, q.Tabs[0].Facts); diff != "" {
		t.Errorf("Home facts (-want +got):\n%s", diff)
	}
}

// uncheckedLookup is the fake store whose check for a newer cli is still on its way.
type uncheckedLookup struct{ fakeLookup }

// Release names no release while the check is on its way.
func (uncheckedLookup) Release() (Update, bool) {
	return Update{}, false
}

// The update row names the cli's newer version once the check is in, and what an update covers while it is on its
// way.
func TestTheUpdateRowNamesTheNewerCLI(t *testing.T) {
	checking := aHome
	checking.Lookup = uncheckedLookup{}

	got := []string{updateRow(t, aHome), updateRow(t, checking)}

	want := []string{"cli " + fixture.Version + " -> " + fixture.NewerVersion, "the cli, the stack and the features"}
	// Require the version once known and the parts while the check runs
	if !cmp.Equal(want, got) {
		t.Errorf("update row = %q, want %q", got, want)
	}
}

// updateRow is what the home tab's update row says beside its label.
func updateRow(t *testing.T, h Home) string {
	t.Helper()
	q, _ := Next(h, nil)
	i := slices.IndexFunc(q.Tabs[0].Options, func(o Option) bool { return o.Value == "update" })
	// Stop where the home tab lacks the update
	if i < 0 {
		t.Fatalf("Home lacks the update row: %v", optionValues(q.Tabs[0].Options))
	}
	return q.Tabs[0].Options[i].Columns[0].Value
}

// aHomeWithKeys is aHome holding a sign-in, an SSH key an agent holds and an age key this machine lacks.
func aHomeWithKeys() Home {
	h := aHome
	h.SignIns = []SignIn{{Name: fixture.OtherSecret + "_SIGNIN", StandIns: true, SignedIn: true}}
	h.Keys = []BoundKey{
		{Name: fixture.Key, Kind: config.KeySSH, Destinations: []string{fixture.Host}, Agent: status.Ready},
		{Name: fixture.AgeKey, Kind: config.KeyAge},
	}
	return h
}

// The secrets tab lists the secrets, the sign-ins and the keys in one list, each row naming its kind, its state and
// the hosts it serves, and a secret's row when it ends.
func TestTheSecretsTabListsEveryKindInOneList(t *testing.T) {
	h := aHomeWithKeys()
	h.Secrets = []Secret{h.Secrets[0], {Name: h.Secrets[1].Name, Set: h.Secrets[1].Set, Expires: fixture.FarAheadText}}

	q, _ := Next(h, nil)

	secrets := q.Tabs[slices.IndexFunc(q.Tabs, func(x Tab) bool { return x.Name == secretsTab })]
	var rows [][]string
	// Take every row that holds a kind
	for _, o := range secrets.Options {
		// Take a row with columns, leaving out the actions
		if len(o.Columns) > 0 {
			rows = append(rows, append([]string{o.Shown()}, Plain(o.Columns)...))
		}
	}
	want := [][]string{
		{fixture.Secret, "secret", string(status.Waiting), fixture.Subdomain, unnamedEnd},
		{fixture.OtherSecret, "secret", string(status.Set), none, "on " + fixture.FarAhead.Format(time.DateOnly)},
		{fixture.OtherSecret + "_SIGNIN", "sign-in", string(status.SignedIn), none, "renewed by the host"},
		{fixture.Key, "ssh key", string(status.Ready), fixture.Host},
		{fixture.AgeKey, "age key", string(status.Missing), none},
	}
	// Require the header and every row by its kind
	if !cmp.Equal([]string{"NAME", "KIND", "STATE", "HOSTS", "ENDS"}, secrets.Header) || !cmp.Equal(want, rows) {
		t.Errorf("Secrets = %v with rows %v, want %v", secrets.Header, rows, want)
	}
}

// A key's row on the secrets tab leads into the key's own detail, as a pick on the keys' tab does.
func TestAKeyOnTheSecretsTabLeadsIntoItsDetail(t *testing.T) {
	h := aHomeWithKeys()
	q, _ := Next(h, nil)
	secrets := q.Tabs[slices.IndexFunc(q.Tabs, func(x Tab) bool { return x.Name == secretsTab })]
	i := slices.IndexFunc(secrets.Options, func(o Option) bool { return o.Shown() == fixture.Key })
	// Stop where the tab lacks the key
	if i < 0 {
		t.Fatalf("Secrets lacks the key %s", fixture.Key)
	}

	fromHome, _ := Next(h, Answers{}.With("do", []string{secretsTab, secrets.Options[i].Value}))
	fromKeys, _ := Next(h, Answers{}.With("do", []string{credential}).With("view", []string{keysTab, fixture.Key}))

	// Require the key's detail both ways
	if !cmp.Equal(fromKeys, fromHome, cmpopts.IgnoreFields(Question{}, "Check")) || len(fromHome.Facts) == 0 {
		t.Errorf("from the secrets = %+v, want %+v", fromHome, fromKeys)
	}
}

// A tab's own rows leave out the rows of the groups it holds.
func TestATabsOwnRowsLeaveItsGroupsOut(t *testing.T) {
	tab := Tab{Groups: []Group{{Name: jobsTab}}, Options: []Option{{Value: fixture.Feature}, {Value: fixture.Job, Group: jobsTab}, {Value: fixture.OtherFeature}}}

	got := optionValues(tab.Own())

	// Require the own rows alone, in their order
	if want := []string{fixture.Feature, fixture.OtherFeature}; !cmp.Equal(want, got) {
		t.Errorf("Own() = %v, want %v", got, want)
	}
}

// grouping is a home tab's group as the home shows it: its name, the labels of its columns and its rows' labels.
type grouping struct {
	Group  Group
	Labels []string
}

// groupIn reads a home tab's one group and its rows.
func groupIn(t *testing.T, h Home, tab string) grouping {
	t.Helper()
	q, _ := Next(h, nil)
	i := slices.IndexFunc(q.Tabs, func(x Tab) bool { return x.Name == tab })
	// Stop where the home lacks the tab or the tab holds other than one group
	if i < 0 || len(q.Tabs[i].Groups) != 1 {
		t.Fatalf("home lacks %s with one group: %v", tab, tabNames(q))
	}
	g := grouping{Group: q.Tabs[i].Groups[0]}
	// Take every row of the group
	for _, o := range q.Tabs[i].Options {
		// Take a row the group holds
		if o.Group == g.Group.Name {
			g.Labels = append(g.Labels, o.Shown())
		}
	}
	return g
}

// pickInGroup picks the row of a home tab's group whose label names it.
func pickInGroup(t *testing.T, h Home, tab, label string) []string {
	t.Helper()
	q, _ := Next(h, nil)
	rows := q.Tabs[slices.IndexFunc(q.Tabs, func(x Tab) bool { return x.Name == tab })].Options
	j := slices.IndexFunc(rows, func(o Option) bool { return o.Group != "" && o.Shown() == label })
	// Stop where the group lacks the row
	if j < 0 {
		t.Fatalf("%s lacks a grouped row %q", tab, label)
	}
	return []string{tab, rows[j].Value}
}

// The tools tab holds the jobs as a group below the features, a job's row leading into the job's own detail.
func TestTheToolsTabHoldsTheJobsAsAGroup(t *testing.T) {
	h := aHome
	h.Jobs = []config.Job{{Name: fixture.Job, Project: fixture.Project, From: config.FromMain}}

	got := groupIn(t, h, toolsTab)
	fromHome, _ := Next(h, Answers{}.With("do", pickInGroup(t, h, toolsTab, fixture.Job)))
	fromJobs, _ := Next(h, Answers{}.With("do", []string{"job"}).With("view", []string{jobsTab, fixture.Job}))

	// Require the jobs' group and the job's detail both ways
	if want := (grouping{Group{Name: jobsTab, Header: JobHeader}, []string{fixture.Job}}); !cmp.Equal(want, got) || !cmp.Equal(fromJobs, fromHome, cmpopts.IgnoreFields(Question{}, "Check")) {
		t.Errorf("Tools group = %+v, want %+v; from the tools = %+v, want %+v", got, want, fromHome, fromJobs)
	}
}

// The activity tab holds the names the firewall refused as a group below the approvals, a name's row leading into
// allowing it, as a pick on the firewall's blocked tab does.
func TestTheActivityTabHoldsTheBlockedNamesAsAGroup(t *testing.T) {
	h := aHome
	h.Blocked = []blocked.Name{{Name: fixture.RefusedName, Attempts: 3, LastSeen: fixture.Now}}

	got := groupIn(t, h, activityTab)
	fromHome, _ := Next(h, Answers{}.With("do", pickInGroup(t, h, activityTab, fixture.RefusedName)))
	fromFirewall, _ := Next(h, Answers{}.With("do", []string{"firewall"}).With("view", []string{blockedName, fixture.RefusedName}))

	// Require the blocked names' group and the allowing both ways
	if want := (grouping{Group{Name: blockedName, Header: BlockedHeader}, []string{fixture.RefusedName}}); !cmp.Equal(want, got) || !cmp.Equal(fromFirewall, fromHome, cmpopts.IgnoreFields(Question{}, "Check")) {
		t.Errorf("Activity group = %+v, want %+v; from the activity = %+v, want %+v", got, want, fromHome, fromFirewall)
	}
}

// aHomeWithAccess is aHome holding keys and a refused name, with the access its host process reads: hosts it reaches
// in the run and the build, a secret with scopes beyond the features, a sign-in, what this machine hands the cage and
// a feature that lifts its limits.
func aHomeWithAccess() Home {
	h := aHomeWithKeys()
	h.Blocked = []blocked.Name{{Name: fixture.RefusedName, Attempts: 3, LastSeen: fixture.Now}}
	h.Installed = []Installed{{Package: toolPkg, Tag: fixture.Major}}
	h.SignIns = append(h.SignIns, SignIn{Name: fixture.SignIn, StandIns: true, SignedIn: true})
	h.Access = access.Access{
		Reach: []access.Reach{
			{Phase: config.Run, Host: fixture.Host, Ports: []int{fixture.Port}, Secrets: []string{fixture.Secret}},
			{Phase: config.Run, Host: fixture.OtherHost, Ports: []int{fixture.Port}, Until: fixture.InAnHourText},
			{Phase: config.Build, Host: fixture.ThirdHost, Ports: []int{fixture.Port}},
		},
		Secrets: []access.Secret{
			{Name: fixture.Secret, Host: fixture.Host, Scopes: []string{"admin:org", "repo", "delete_repo"}, More: []string{"admin:org", "delete_repo"}, Declared: true, Since: fixture.Now},
			{Name: fixture.OtherSecret, Kind: access.FineGrained, Link: fixture.TokenSettings, Expires: fixture.InAnHourText},
		},
		SignIns:     []access.SignIn{{Name: fixture.SignIn, StandIns: true, SignedIn: true, Scopes: []string{"repo"}, ScopesNamed: true}},
		FromMachine: []access.Forward{{What: fixture.HomeDir, Mode: access.ReadOnly, Via: access.Engine}, {What: "SSH agent", Mode: access.Forwarded, Via: "VS Code", Issue: "#160"}},
		Widen:       []access.Widening{{Feature: toolPkg, Privileged: true}},
	}
	return h
}

// refusedLately sums up the one name aHomeWithAccess holds refused.
var refusedLately = "1 name in " + strconv.Itoa(blocked.SpanDays) + " days"

// The home tab shows what the cage can do below its own rows, each section a group of its own: the hosts it reaches,
// the tokens, the keys, what this machine hands it, the features that widen it and the names the firewall refused.
func TestTheHomeTabShowsWhatTheCageCanDo(t *testing.T) {
	groups, labels := sections(aHomeWithAccess())
	want := map[string][]string{
		"":                  {"cage", "update"},
		"Reaches":           {"2 hosts, 1 with a secret, 1 closing"},
		"Tokens":            {fixture.Secret, fixture.OtherSecret, fixture.SignIn},
		"Keys":              {fixture.Key, fixture.AgeKey},
		"From this machine": {"mounts", "VS Code forwards"},
		"Features widen":    {toolPkg},
		"Blocked":           {refusedLately},
	}
	// Require every section in order with its rows
	if !cmp.Equal([]string{"Reaches", "Tokens", "Keys", "From this machine", "Features widen", "Blocked"}, groups) || !cmp.Equal(want, labels) {
		t.Errorf("Home = groups %v, rows %v, want %v", groups, labels, want)
	}
}

// A row of the overview opens what changes it: the hosts, a token's or a key's detail, the cage, a feature's detail,
// and the names the firewall refused.
// A read of the access that failed shows as unread in one row in place of the sections it holds, and the keys and the
// refused names, which the home reads apart, stay.
func TestAnUnreadAccessShowsAsUnread(t *testing.T) {
	h := aHomeWithAccess()
	h.AccessErr = errors.New("read the access: unreachable")

	groups, labels := sections(h)

	want := map[string][]string{
		"":        {"cage", "update"},
		"Access":  {"unread"},
		"Keys":    {fixture.Key, fixture.AgeKey},
		"Blocked": {refusedLately},
	}
	// Require the unread row in place of what the read holds, and the rest in order
	if !cmp.Equal([]string{"Access", "Keys", "Blocked"}, groups) || !cmp.Equal(want, labels) {
		t.Errorf("Home = groups %v, rows %v, want %v", groups, labels, want)
	}
}

// A home whose cage a machine home runs names where its access is held in one row, in place of the sections its
// read holds, and the keys and the refused names stay.
func TestAMachineHomesAccessShowsWhereItIsHeld(t *testing.T) {
	h := aHomeWithAccess()
	h.OnMachine, h.Access = true, access.Access{}

	groups, labels := sections(h)

	// Require the row that names where the access is held in place of what the read holds
	if !cmp.Equal([]string{"Access", "Keys", "Blocked"}, groups) || !cmp.Equal([]string{"held by the machine home"}, labels["Access"]) {
		t.Errorf("Home = groups %v, rows %v, want the access held by the machine home", groups, labels)
	}
}

// sections reads a home's home tab: the names of its groups in order, and the rows of each by its group, the tab's
// own rows by their values.
func sections(h Home) ([]string, map[string][]string) {
	q, _ := Next(h, nil)
	glanced := q.Tabs[0]
	var groups []string
	// Take every section's name
	for _, g := range glanced.Groups {
		groups = append(groups, g.Name)
	}
	labels := map[string][]string{}
	// Take every row of every section
	for _, o := range glanced.Options {
		labels[o.Group] = append(labels[o.Group], o.Shown())
	}
	labels[""] = optionValues(glanced.Own())
	return groups, labels
}

// The overview keeps the mark of every warning the access carries: rights beyond the features' need, rights it cannot
// read, a secret near its end, a feature with full privileges and what an editor forwards, each once in the cell it
// marks with the rights beyond the need last, and leaves a cell with nothing to say out.
func TestTheOverviewKeepsTheMarksOfItsWarnings(t *testing.T) {
	q, _ := Next(aHomeWithAccess(), nil)
	rows := q.Tabs[0].Options
	cases := map[string][]Cell{
		fixture.Secret:      {{Value: fixture.Host}, {Value: "repo + admin:org, delete_repo", State: status.More}},
		fixture.OtherSecret: {{Value: "in 1h", State: status.Expiring}, {State: status.RightsUnknown}},
		toolPkg:             {{Value: "privileged", State: status.Privileged}},
		"VS Code forwards":  {{Value: "SSH agent, #160", State: status.Forwarded}},
		"mounts":            {{Value: fixture.HomeDir + " read-only"}},
		fixture.SignIn:      {{Value: "sign-in"}, {Value: "repo", State: status.SignedIn}},
		fixture.AgeKey:      {{Value: "logs in nowhere"}, {Value: "signs nothing"}, {Value: "closed"}},
	}
	// Look at every row that warns, and at one with nothing to warn of
	for label, want := range cases {
		i := slices.IndexFunc(rows, func(o Option) bool { return o.Group != "" && o.Shown() == label })
		// Require the row with each mark once, in the cell it marks
		if i < 0 || !cmp.Equal(want, rows[i].Columns) {
			t.Errorf("%s = %+v, want %+v", label, rows, want)
		}
	}
}

func TestTheOverviewsRowsOpenWhatChangesThem(t *testing.T) {
	q, _ := Next(aHomeWithAccess(), nil)
	rows := q.Tabs[0].Options
	cases := map[string]string{
		"2 hosts, 1 with a secret, 1 closing": hostsTab,
		fixture.Secret:                        secretsTab,
		fixture.Key:                           secretsTab,
		fixture.SignIn:                        secretsTab,
		"mounts":                              homeTab,
		toolPkg:                               toolsTab,
		refusedLately:                         activityTab,
	}
	// Follow every row to the place it opens
	for label, tab := range cases {
		i := slices.IndexFunc(rows, func(o Option) bool { return o.Group != "" && o.Shown() == label })
		// Stop where the overview lacks the row
		if i < 0 {
			t.Fatalf("Home lacks %q", label)
		}
		to := rows[i].Opens
		at := slices.IndexFunc(q.Tabs, func(t Tab) bool { return t.Name == to.Tab })

		// Require the tab that changes the row
		if to.Tab != tab || at < 0 {
			t.Fatalf("%s opens %+v, want a tab the view holds named %s", label, to, tab)
		}
		// Require the row the cursor rests on, where the place names one
		if to.Row != "" && !slices.ContainsFunc(q.Tabs[at].Options, func(o Option) bool { return o.Value == to.Row }) {
			t.Errorf("%s opens %+v, a row %s lacks", label, to, to.Tab)
		}
	}
}

// Outside a home the home offers what works there: making the home, and the secrets kept on the host.
func TestOutsideAHomeTheHomeOffersInitAndTheSecrets(t *testing.T) {
	q, _ := Next(Home{Dir: aHome.Dir}, nil)

	// Require the two tabs, the home tab making the home
	if got := tabNames(q); !cmp.Equal([]string{homeTab, secretsTab}, got) || !cmp.Equal([]string{"init"}, optionValues(q.Tabs[0].Options)) {
		t.Errorf("home outside = tabs %v, first rows %v, want Home with init and Secrets", got, optionValues(q.Tabs[0].Options))
	}
}

// The home view's rows and keys answer with the values their groups' own views answer with, free of control characters.
func TestTheHomeAnswersWithTheGroupsOwnValues(t *testing.T) {
	q, _ := Next(aHome, nil)

	// Check every tab
	for _, tab := range q.Tabs {
		// Require every row's value in plain characters
		for _, o := range append(slices.Clone(tab.Options), keyRows(tab.Keys)...) {
			// Report a value holding a control character
			if strings.ContainsFunc(o.Value, unicode.IsControl) {
				t.Errorf("%s: value %q holds a control character", tab.Name, o.Value)
			}
		}
	}
}

// Every home tab that stands for a group's tab, and every home key that leads to one, names a tab the group's own view
// holds.
func TestTheHomeRoutesLeadToTheGroupsTabs(t *testing.T) {
	routes := maps.Clone(homeRoutes)
	// Take the route of every key leading to a tab
	for _, keys := range homeKeys {
		// Take a key's route where it names a tab
		for _, k := range keys {
			// Leave out a key leading to the group's own question
			if k.Route.Tab != "" {
				routes[k.Help] = k.Route
			}
		}
	}
	// Check every route
	for name, to := range routes {
		q, _ := Next(aHome, Answers{}.With("do", []string{to.Group}))

		// Require the group's view to hold the tab
		if !slices.Contains(tabNames(q), to.Tab) {
			t.Errorf("%s: %s holds tabs %v, want %s", name, to.Group, tabNames(q), to.Tab)
		}
	}
}

// pickIn picks the row of a home tab whose label or value the group's own tab names.
func pickIn(t *testing.T, tab string, value string) []string {
	t.Helper()
	q, _ := Next(aHome, nil)
	i := slices.IndexFunc(q.Tabs, func(x Tab) bool { return x.Name == tab })
	// Stop where the home lacks the tab
	if i < 0 {
		t.Fatalf("home lacks the tab %s", tab)
	}
	rows := append(slices.Clone(q.Tabs[i].Options), keyRows(q.Tabs[i].Keys)...)
	j := slices.IndexFunc(rows, func(o Option) bool { return o.Value == value })
	// Stop where the tab lacks the row
	if j < 0 {
		t.Fatalf("%s lacks a row for %q", tab, value)
	}
	return []string{tab, rows[j].Value}
}

// keyRows reads a tab's keys as rows by the values they answer with.
func keyRows(keys []Key) []Option {
	out := make([]Option, len(keys))
	// Take every key's value
	for i, k := range keys {
		out[i] = Option{Value: k.Value}
	}
	return out
}

// A pick in a home tab leads into the dialog of its group as a pick in the group's own view does, asking the same
// questions and ending in the same commands.
func TestAPickInTheHomeLeadsIntoItsGroup(t *testing.T) {
	cases := map[string]struct {
		home, group Answers
	}{
		"a host's removal": {
			Answers{}.With("do", pickIn(t, hostsTab, fixture.Host)).With("action", []string{remove}).With(ReviewKey, []string{yes}),
			Answers{}.With("do", []string{"firewall"}).With("view", []string{"Allowed", fixture.Host}).With("action", []string{remove}).With(ReviewKey, []string{yes}),
		},
		"a new order of the tools": {
			Answers{}.With("do", []string{toolsTab, Order, toolPkg, toolPkg}),
			Answers{}.With("do", []string{"feature"}).With("view", []string{installedTab, Order, toolPkg, toolPkg}),
		},
		"the keys one key away": {
			Answers{}.With("do", pickIn(t, secretsTab, "+keys")),
			Answers{}.With("do", []string{credential}).With("tab", []string{keysTab}),
		},
		"the cage from the home tab": {
			Answers{}.With("do", pickIn(t, homeTab, "cage")),
			Answers{}.With("do", []string{"cage"}),
		},
	}
	// Follow every pick both ways
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			fromHome, homeDone := Next(aHome, c.home)
			fromGroup, groupDone := Next(aHome, c.group)
			planned, grouped := Plan(aHome, c.home), Plan(aHome, c.group)

			// Require the same next question and the same commands
			if homeDone != groupDone || !cmp.Equal(fromGroup, fromHome, cmpopts.IgnoreFields(Question{}, "Check")) || !cmp.Equal(grouped, planned) {
				t.Errorf("from the home = %+v, %v, %v, want %+v, %v, %v", fromHome, homeDone, planned, fromGroup, groupDone, grouped)
			}
		})
	}
}

// The duration choice describes each time it offers, and the way to type another.
func TestTheDurationChoiceDescribesEachTime(t *testing.T) {
	q, _ := forQuestion(true, nil)(aHome, Answers{})

	want := []Option{
		{Value: always, Label: "For good", Detail: "stays open until you remove it"},
		{Value: "1h", Label: "1 hour", Detail: "closes on its own in an hour"},
		{Value: "8h", Label: "8 hours", Detail: "closes on its own in 8 hours"},
		{Value: "24h", Label: "1 day", Detail: "closes on its own in a day"},
		{Value: typed, Label: "Type a duration…", Detail: "e.g. 90m or 2h30m"},
	}
	// Report options that differ
	if diff := cmp.Diff(want, q.Options); diff != "" {
		t.Errorf("durations (-want +got):\n%s", diff)
	}
}

// The secret choice describes the empty choice and the new secret, and shows each known secret's state in its column.
func TestTheSecretChoiceShowsEachSecretsState(t *testing.T) {
	q, _ := secretQuestion(true, nil)(aHome, Answers{})

	want := []Option{
		{Value: none, Label: "None", Detail: "requests go as they are"},
		{Value: fixture.Secret, Columns: []Cell{{State: status.Waiting}}},
		{Value: fixture.OtherSecret, Columns: []Cell{{State: status.Set}}},
		{Value: fresh, Label: "New secret…", Detail: "name one and set its value"},
	}
	// Report options that differ
	if diff := cmp.Diff(want, q.Options); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
}

// The credential view holds the secrets and, inside a home, the keys, each on its own tab, and outside a home the
// secrets alone.
func TestTheCredentialViewHoldsSecretsAndKeys(t *testing.T) {
	inside, _ := Next(aHome, Answers{}.With("do", []string{"credential"}))
	outside, _ := Next(Home{Dir: aHome.Dir}, Answers{}.With("do", []string{"credential"}))

	// Require both tabs inside a home
	if got := tabNames(inside); !cmp.Equal([]string{secretsTab, keysTab}, got) {
		t.Errorf("tabs inside a home = %v, want Secrets and Keys", got)
	}
	// Require the secrets alone outside a home
	if got := tabNames(outside); !cmp.Equal([]string{secretsTab}, got) {
		t.Errorf("tabs outside a home = %v, want Secrets alone", got)
	}
}

// tabNames lists the names of a view's tabs.
func tabNames(q Question) []string {
	out := make([]string, len(q.Tabs))
	// Take every tab's name
	for i, t := range q.Tabs {
		out[i] = t.Name
	}
	return out
}

// The menu opens at the view of the group a command names, the stores at the feature view's Stores tab, and the
// secrets and the keys at the credential view's tab of theirs.
func TestOpenStartsAtTheGroupsView(t *testing.T) {
	got := []Answers{Open(), Open("firewall"), Open("feature", "store"), Open("secret"), Open("key")}

	want := []Answers{
		nil,
		{{Key: "do", Values: []string{"firewall"}}},
		{{Key: "do", Values: []string{"feature"}}, {Key: "tab", Values: []string{storesTab}}},
		{{Key: "do", Values: []string{"credential"}}, {Key: "tab", Values: []string{secretsTab}}},
		{{Key: "do", Values: []string{"credential"}}, {Key: "tab", Values: []string{keysTab}}},
	}
	// Report answers that differ
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Open() (-want +got):\n%s", diff)
	}
}

// The firewall's view shows every host with its ports, end and who needs it, and a key to prune where one has expired.
func TestTheFirewallViewShowsTheHosts(t *testing.T) {
	q, _ := Next(aHome, Answers{}.With("do", []string{"firewall"}))

	allowed := q.Tabs[0]
	// Require the add row first, then every host with its columns
	if allowed.Options[0].Value != add || len(allowed.Options) != len(aHome.Hosts)+1 {
		t.Errorf("Allowed = %v", allowed.Options)
	}
	// Require the host's ports and end in its columns
	if diff := cmp.Diff([]Cell{{Value: bothPorts}, {Value: "for good"}, {Value: none}, {Value: "user"}}, allowed.Options[1].Columns); diff != "" {
		t.Errorf("host columns (-want +got):\n%s", diff)
	}
	// Require the expired host to read as expired, and the key that prunes it
	if allowed.Options[3].Columns[1] != (Cell{State: status.Expired}) || len(allowed.Keys) != 1 || allowed.Keys[0].Value != prune {
		t.Errorf("expired host = %v, keys %v", allowed.Options[3], allowed.Keys)
	}
}

// Every firewall dialog ends in the command line the CLI runs for it, asking for --yes where the menu asked already.
func TestEveryFirewallDialogEndsInItsCommand(t *testing.T) {
	value := fixture.SecretValue

	dialogs{
		{
			"a new host on the HTTPS port for good",
			[][]string{{"firewall"}, {"Allowed", add}, {fixture.NewHost}, {port}, {always}, {none}, {yes}},
			[]string{"do", "view", "hosts", "ports", "for", "secret", ReviewKey},
			[]Command{{Args: []string{"firewall", "add", fixture.NewHost, "--port", port, "--yes"}}},
		},
		{
			"two hosts on typed ports for a typed time with a new secret, its value given, in two sites",
			[][]string{{"firewall"}, {"Allowed", add}, {fixture.NewHost + " " + fixture.NextHost}, {typed}, {strconv.Itoa(fixture.OtherPort) + ", " + port}, {typed}, {fixture.Duration}, {fresh}, {fixture.NewSecret}, {value}, {request}, {"header", "body"}, {yes}},
			[]string{"do", "view", "hosts", "ports", "portsTyped", "for", "forTyped", "secret", "secretName", "value:" + fixture.NewSecret, "carry", "inject", ReviewKey},
			[]Command{
				{Args: []string{"secret", "add", fixture.NewSecret, "--no-bind-hint"}, Stdin: &value},
				{Args: []string{"firewall", "add", fixture.NewHost, fixture.NextHost, "--port", bothPorts, "--for", fixture.Duration, "--secret", fixture.NewSecret, "--inject", "header,body", "--yes"}},
			},
		},
		{
			"a host with a new secret left waiting",
			[][]string{{"firewall"}, {"Allowed", add}, {fixture.NewHost}, {port}, {always}, {fresh}, {fixture.NewSecret}, {""}, {request}, {"header"}, {yes}},
			[]string{"do", "view", "hosts", "ports", "for", "secret", "secretName", "value:" + fixture.NewSecret, "carry", "inject", ReviewKey},
			[]Command{{Args: []string{"firewall", "add", fixture.NewHost, "--port", port, "--secret", fixture.NewSecret, "--inject", "header", "--yes"}}},
		},
		{
			"a host's ports",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {changePorts}, {port}, {yes}},
			[]string{"do", "view", "action", "ports", ReviewKey},
			[]Command{{Args: []string{"firewall", "add", fixture.Host, "--port", port, "--yes"}}},
		},
		{
			"a host's end",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {changeEnd}, {"8h"}, {yes}},
			[]string{"do", "view", "action", "for", ReviewKey},
			[]Command{{Args: []string{"firewall", "add", fixture.Host, "--for", "8h", "--yes"}}},
		},
		{
			"a host opened for good again",
			[][]string{{"firewall"}, {"Allowed", fixture.ThirdHost}, {changeEnd}, {always}, {yes}},
			[]string{"do", "view", "action", "for", ReviewKey},
			[]Command{{Args: []string{"firewall", "add", fixture.ThirdHost, "--for", config.OpenForGood, "--yes"}}},
		},
		{
			"a host's secret taken off",
			[][]string{{"firewall"}, {"Allowed", fixture.Subdomain}, {changeSecret}, {none}, {yes}},
			[]string{"do", "view", "action", "secret", ReviewKey},
			[]Command{{Args: []string{"firewall", "add", fixture.Subdomain, "--secret", config.WithoutSecret, "--yes"}}},
		},
		{
			"a host's secret",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {changeSecret}, {fixture.OtherSecret}, {request}, {"header"}, {yes}},
			[]string{"do", "view", "action", "secret", "carry", "inject", ReviewKey},
			[]Command{{Args: []string{"firewall", "add", fixture.Host, "--secret", fixture.OtherSecret, "--inject", "header", "--yes"}}},
		},
		{
			"a host's secret shown as the client certificate, which asks no sites of a request",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {changeSecret}, {fixture.OtherSecret}, {config.Cert}, {yes}},
			[]string{"do", "view", "action", "secret", "carry", ReviewKey},
			[]Command{{Args: []string{"firewall", "add", fixture.Host, "--secret", fixture.OtherSecret, "--inject", config.Cert, "--yes"}}},
		},
		{
			"removing a host",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {remove}, {yes}},
			[]string{"do", "view", "action", ReviewKey},
			[]Command{{Args: []string{"firewall", "rm", fixture.Host, "--yes"}}},
		},
		{
			"stepping back from a host",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {back}},
			[]string{"do", "view", "action"},
			nil,
		},
		{
			"pruning the expired hosts",
			[][]string{{"firewall"}, {"Allowed", prune}, {yes}},
			[]string{"do", "view", ReviewKey},
			[]Command{{Args: []string{"firewall", "prune", "--yes"}}},
		},
	}.check(t, aHome)
}

// A host's detail shows its facts, and offers the removal for a host the user added.
func TestAHostsDetailShowsItsFacts(t *testing.T) {
	asked, _ := walk(t, aHome, []string{"firewall"}, []string{"Allowed", fixture.Host}, []string{back})

	got := asked[2]
	// Require the facts of the host
	if diff := cmp.Diff([]Fact{{Label: "Ports", Value: bothPorts}, {Label: "Closes", Value: "for good"}, {Label: "Secret", Value: none}, {Label: "Needed by", Value: "user"}}, got.Facts); diff != "" {
		t.Errorf("facts (-want +got):\n%s", diff)
	}
	// Require the removal among the actions, and Back last
	if n := len(got.Options); n != 5 || got.Options[3].Value != remove || got.Options[4].Value != back {
		t.Errorf("actions = %v", got.Options)
	}
}

// Removing a host a feature still needs names the feature that keeps it open.
func TestRemovingAHostNamesWhoKeepsItOpen(t *testing.T) {
	asked, _ := walk(t, aHome, []string{"firewall"}, []string{"Allowed", fixture.OtherHost}, []string{remove}, []string{yes})

	// Require the feature named
	if want := (Row{Label: "Needed by", Value: fixture.Store + "/" + fixture.Feature}); !slices.Contains(asked[3].Rows, want) {
		t.Errorf("rows = %v, want %v among them", asked[3].Rows, want)
	}
}

// Changing a host's secret starts at the secret it carries and the way it carries it, the client certificate
// included.
func TestChangingASecretStartsAtTheHostsWay(t *testing.T) {
	h := aHomeWith(config.Host{Name: fixture.NewHost, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.OtherSecret, Inject: []string{config.Cert}}}})

	asked, _ := walk(t, h, []string{"firewall"}, []string{"Allowed", fixture.NewHost}, []string{changeSecret}, []string{fixture.OtherSecret}, []string{config.Cert}, []string{yes})

	// Require the secret and the client certificate as the starts
	if secret, carry := asked[3], asked[4]; !cmp.Equal([]string{fixture.OtherSecret}, secret.Default) || !cmp.Equal([]string{config.Cert}, carry.Default) {
		t.Errorf("starts = %v, %v, want %s and %s", secret.Default, carry.Default, fixture.OtherSecret, config.Cert)
	}
}

// Changing a host's secret starts at the sites of a request it carries the secret in.
func TestChangingASecretStartsAtTheHostsSites(t *testing.T) {
	asked, _ := walk(t, aHome, []string{"firewall"}, []string{"Allowed", fixture.Subdomain}, []string{changeSecret}, []string{fixture.Secret}, []string{request}, []string{"header"}, []string{yes})

	// Require the request and the host's sites as the starts
	if carry, sites := asked[4], asked[5]; !cmp.Equal([]string{request}, carry.Default) || !cmp.Equal([]string{"header", "body"}, sites.Default) {
		t.Errorf("starts = %v, %v, want %s and the header and body", carry.Default, sites.Default, request)
	}
}

// Changing a host's ports starts at the ports it opens, typed where the usual ones miss them.
func TestChangingPortsStartsAtTheHostsPorts(t *testing.T) {
	h := aHomeWith(config.Host{Name: fixture.NewHost, Ports: []int{fixture.OtherPort}})

	usual, _ := walk(t, aHome, []string{"firewall"}, []string{"Allowed", fixture.Host}, []string{changePorts}, []string{port}, []string{yes})
	other, _ := walk(t, h, []string{"firewall"}, []string{"Allowed", fixture.NewHost}, []string{changePorts}, []string{typed}, []string{port}, []string{yes})

	// Require the usual ports the host opens as the start
	if !cmp.Equal([]string{bothPorts}, usual[3].Default) {
		t.Errorf("usual start = %v, want %s", usual[3].Default, bothPorts)
	}
	// Require the typed ports with the host's own as the start
	if !cmp.Equal([]string{typed}, other[3].Default) || !cmp.Equal([]string{strconv.Itoa(fixture.OtherPort)}, other[4].Default) {
		t.Errorf("typed start = %v, %v, want typing from %d", other[3].Default, other[4].Default, fixture.OtherPort)
	}
}

// aHomeWith is the home above with one more host.
func aHomeWith(host config.Host) Home {
	h := aHome
	h.Hosts = append(slices.Clone(aHome.Hosts), host)
	return h
}

// A host o3s itself needs offers its removal, which takes it off the allowlist.
func TestAHostO3sNeedsOffersItsRemoval(t *testing.T) {
	h := aHomeWith(config.Host{Name: fixture.NewHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{"o3s"}}})

	asked, _ := walk(t, h, []string{"firewall"}, []string{"Allowed", fixture.NewHost}, []string{remove}, []string{yes})

	// Require the removal among the actions, and Back last
	if got := asked[2].Options; len(got) != 5 || got[3].Value != remove || got[4].Value != back {
		t.Errorf("actions = %v", got)
	}
	// Require the host named as gone with its ports, started off the action
	if want := []Row{{Label: "Host", Value: fixture.NewHost}, {Label: "Ports", Value: port}}; !cmp.Equal(want, asked[3].Rows) || asked[3].Action.Verb != "Remove" {
		t.Errorf("rows = %v, action %+v, want %v and a removal", asked[3].Rows, asked[3].Action, want)
	}
}

// Removing a host o3s shares with a feature names the feature that keeps it open for the build.
func TestRemovingAHostO3sSharesNamesTheFeature(t *testing.T) {
	feature := fixture.Store + "/" + fixture.Feature
	h := aHomeWith(config.Host{Name: fixture.NewHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{feature, "o3s"}}})

	asked, _ := walk(t, h, []string{"firewall"}, []string{"Allowed", fixture.NewHost}, []string{remove}, []string{yes})

	// Require the feature named for the build
	if want := (Row{Label: "Needed by", Value: feature + " (build)"}); !slices.Contains(asked[3].Rows, want) {
		t.Errorf("rows = %v, want %v among them", asked[3].Rows, want)
	}
}

// Every secret, project, cage, update and init dialog ends in the command lines the CLI runs for it.
func TestEveryOtherDialogEndsInItsCommand(t *testing.T) {
	value := fixture.SecretValue

	dialogs{
		{
			"a new secret bound to a host, into the sites chosen",
			[][]string{{"credential"}, {"Secrets", add}, {fixture.NewSecret}, {value}, {yes}, {fixture.Host}, {request}, {"header", "body"}, {yes}},
			[]string{"do", "view", "name", "value", "bind", "host", "carry", "inject", ReviewKey},
			[]Command{{Args: []string{"secret", "add", fixture.NewSecret, "--no-bind-hint"}, Stdin: &value}, {Args: []string{"firewall", "add", fixture.Host, "--secret", fixture.NewSecret, "--inject", "header,body", "--yes"}}},
		},
		{
			"a new secret bound to a host as the client certificate",
			[][]string{{"credential"}, {"Secrets", add}, {fixture.NewSecret}, {value}, {yes}, {fixture.Host}, {config.Cert}, {yes}},
			[]string{"do", "view", "name", "value", "bind", "host", "carry", ReviewKey},
			[]Command{{Args: []string{"secret", "add", fixture.NewSecret, "--no-bind-hint"}, Stdin: &value}, {Args: []string{"firewall", "add", fixture.Host, "--secret", fixture.NewSecret, "--inject", config.Cert, "--yes"}}},
		},
		{
			"a new secret bound later",
			[][]string{{"credential"}, {"Secrets", add}, {fixture.NewSecret}, {value}, {notNow}, {yes}},
			[]string{"do", "view", "name", "value", "bind", ReviewKey},
			[]Command{{Args: []string{"secret", "add", fixture.NewSecret, "--no-bind-hint"}, Stdin: &value}},
		},
		{
			"a value encrypted into a project's file to a new age key",
			[][]string{{"credential"}, {"Secrets", encrypt}, {fixture.NewSecret}, {"github.com/" + fixture.Repo}, {fixture.SecretsFile}, {newKey}, {fixture.AgeKey}, {value}, {yes}},
			[]string{"do", "view", "name", "project", "file", "key", "keyName", "value", ReviewKey},
			[]Command{{Args: []string{"key", "add", fixture.AgeKey, "--age"}}, {Args: []string{"secret", "add", fixture.NewSecret, "--sops", fixture.SecretsFile, "--project", "github.com/" + fixture.Repo, "--key", fixture.AgeKey}, Stdin: &value}},
		},
		{
			"a value replacing the one a secret holds",
			[][]string{{"credential"}, {"Secrets", fixture.OtherSecret}, {replaceValue}, {value}, {yes}},
			[]string{"do", "view", "action", "value", ReviewKey},
			[]Command{{Args: []string{"secret", "add", fixture.OtherSecret, "--no-bind-hint"}, Stdin: &value}},
		},
		{
			"a value for a secret a host carries",
			[][]string{{"credential"}, {"Secrets", fixture.Secret}, {setValue}, {value}, {yes}},
			[]string{"do", "view", "action", "value", ReviewKey},
			[]Command{{Args: []string{"secret", "add", fixture.Secret, "--no-bind-hint"}, Stdin: &value}},
		},
		{
			"removing a secret's value",
			[][]string{{"credential"}, {"Secrets", fixture.OtherSecret}, {remove}, {yes}},
			[]string{"do", "view", "action", ReviewKey},
			[]Command{{Args: []string{"secret", "rm", fixture.OtherSecret, "--yes"}}},
		},
		{
			"two projects, the firewall opened first for the one it blocks",
			[][]string{{"project"}, {"Projects", add}, {fixture.Repo + " " + fixture.NestedRepo}, {yes}},
			[]string{"do", "view", "repos", ReviewKey},
			[]Command{{Args: []string{"firewall", "add", "github.com", "--port", strconv.Itoa(fixture.OtherPort), "--yes"}}, {Args: []string{"project", "add", fixture.Repo, fixture.NestedRepo}}},
		},
		{
			"a project the firewall lets through",
			[][]string{{"project"}, {"Projects", add}, {fixture.NestedRepo}, {yes}},
			[]string{"do", "view", "repos", ReviewKey},
			[]Command{{Args: []string{"project", "add", fixture.NestedRepo}}},
		},
		{
			"a new project",
			[][]string{{"project"}, {"Projects", create}, {fixture.Repo}, {yes}},
			[]string{"do", "view", "repos", ReviewKey},
			[]Command{{Args: []string{"project", "create", fixture.Repo}}},
		},
		{
			"removing a project once its name is typed back",
			[][]string{{"project"}, {"Projects", "github.com/" + fixture.Repo}, {remove}, {yes, fixture.Repo}},
			[]string{"do", "view", "action", ReviewKey},
			[]Command{{Args: []string{"project", "rm", "github.com/" + fixture.Repo, "--yes"}}},
		},
		{
			"keeping a project whose name is typed back wrong",
			[][]string{{"project"}, {"Projects", "github.com/" + fixture.Repo}, {remove}, {yes, fixture.OtherRepo}},
			[]string{"do", "view", "action", ReviewKey},
			nil,
		},
		{
			"the shell, on the real terminal",
			[][]string{{"cage"}, {cageTab, shell}},
			[]string{"do", "view"},
			[]Command{{Args: []string{"cage", "shell"}, Terminal: true}},
		},
		{
			"the marked parts of an update, the cli among them, opening the menu again on the new binary",
			[][]string{{"update"}, {"Update", CLI, Image}, {yes}},
			[]string{"do", "view", ReviewKey},
			[]Command{{Args: []string{"update", CLI, Image, "--yes"}, Restart: true}},
		},
		{
			"the marked parts of an update without the cli",
			[][]string{{"update"}, {"Update", Image}, {yes}},
			[]string{"do", "view", ReviewKey},
			[]Command{{Args: []string{"update", Image, "--yes"}}},
		},
		{
			"an update with nothing marked, which goes back to the view and runs nothing",
			[][]string{{"update"}, {"Update"}},
			[]string{"do", "view"},
			nil,
		},
	}.check(t, aHome)

	// Check the dialogs outside a home
	dialogs{
		{
			"a new home inside its VM, its isolation first, then its review, ticking off its steps",
			[][]string{{"init"}, {InVM}, {yes}},
			[]string{"do", "where", ReviewKey},
			[]Command{{Args: []string{"init", "--yes", "--name", fixture.HomeName, StepsFlag}, Progress: inVM(false)}, {Home: fixture.HomeName}},
		},
		{
			"a new home on this machine's kernel, on the real terminal",
			[][]string{{"init"}, {InProcess}, {yes}},
			[]string{"do", "where", ReviewKey},
			[]Command{{Args: []string{"init", "--dangerously-skip-vm", "--name", fixture.HomeName}, Terminal: true}, {Home: fixture.HomeName}},
		},
	}.check(t, Home{Name: fixture.HomeName, Dir: aHome.Dir, IDE: true})

	// Check the dialog where the menu runs in the browser
	dialogs{
		{
			"a new home whose files alone live here, writing them as its one step",
			[][]string{{"init"}, {InBrowser}, {yes}},
			[]string{"do", "where", ReviewKey},
			[]Command{{Args: []string{"init", "--yes", "--name", fixture.HomeName, StepsFlag}, Progress: &Progress{
				Title: "Creating the o3s home " + fixture.HomeName, Done: "Created the o3s home " + fixture.HomeName,
				Steps: []Step{{Key: StepFiles, Name: "Write the home's files"}},
			}}, {Home: fixture.HomeName}},
		},
	}.check(t, Home{Name: fixture.HomeName, Dir: aHome.Dir, OnMachine: true})
}

// A new home makes itself under the name and the start at boot its review's rows hold, the ones the user edited and
// the defaults of the others.
func TestInitMakesTheHomeTheReviewHolds(t *testing.T) {
	h := Home{Name: homes.Default, Dir: aHome.Dir, Boots: true, IDE: true}
	tests := []struct {
		name   string
		edited Answers
		want   []Command
	}{
		{"its defaults", Answers{}, []Command{{Args: []string{"init", "--yes", "--name", homes.Default, StepsFlag}, Progress: inVMNamed(homes.Default, false)}, {Home: homes.Default}}},
		{"a name of its own", Answers{}.With("homeName", []string{fixture.HomeName}), []Command{{Args: []string{"init", "--yes", "--name", fixture.HomeName, StepsFlag}, Progress: inVM(false)}, {Home: fixture.HomeName}}},
		{"started at boot", Answers{}.With("homeName", []string{fixture.HomeName}).With("boot", []string{yes}), []Command{{Args: []string{"init", "--yes", "--name", fixture.HomeName, StepsFlag, "--start-at-boot"}, Progress: inVM(true)}, {Home: fixture.HomeName}}},
		{"left to the user's start", Answers{}.With("boot", []string{"no"}), []Command{{Args: []string{"init", "--yes", "--name", homes.Default, StepsFlag}, Progress: inVMNamed(homes.Default, false)}, {Home: homes.Default}}},
	}
	// Check every set of edited rows
	for _, tt := range tests {
		a := append(Answers{}.With("do", []string{"init"}).With("where", []string{InVM}), tt.edited...).With(ReviewKey, []string{yes})

		// Report commands that differ
		if diff := cmp.Diff(tt.want, Plan(h, a)); diff != "" {
			t.Errorf("%s: commands (-want +got):\n%s", tt.name, diff)
		}
	}
	a := Answers{}.With("do", []string{"init"}).With("where", []string{InProcess}).With("boot", []string{yes}).With(ReviewKey, []string{yes})
	// Require a home on this machine's kernel started at boot on the real terminal
	if want := []Command{{Args: []string{"init", "--dangerously-skip-vm", "--name", homes.Default, "--start-at-boot"}, Terminal: true}, {Home: homes.Default}}; !cmp.Equal(want, Plan(h, a)) {
		t.Errorf("process at boot = %+v, want %+v", Plan(h, a), want)
	}
}

// A new home inside its VM made where no VS Code reaches the VM offers the shell in its cage next, on the real
// terminal, as the command that opens the cage there.
func TestInitOffersTheShellWhereVSCodeLeavesTheVMOut(t *testing.T) {
	h := Home{Name: fixture.HomeName, Dir: aHome.Dir}
	a := Answers{}.With("do", []string{"init"}).With("where", []string{InVM}).With(ReviewKey, []string{yes})

	got := Plan(h, a)

	want := &NextStep{Label: "o3s cage shell", Note: "opens a shell in the cage", Command: Command{Args: []string{"cage", "shell"}, Terminal: true}}
	// Report a next step that differs
	if len(got) == 0 || got[0].Progress == nil || !cmp.Equal(want, got[0].Progress.Next) {
		t.Errorf("plan = %+v, want the shell offered next", got)
	}
}

// inVM is the progress of a new home made inside its VM, started at boot where asked, which offers its cage next.
func inVM(atBoot bool) *Progress {
	return inVMNamed(fixture.HomeName, atBoot)
}

// inVMNamed is the progress of the home named inside its VM, started at boot where asked, offering the
// administrator's step where the start at boot waits.
func inVMNamed(name string, atBoot bool) *Progress {
	p := &Progress{
		Title: "Creating the o3s home " + name,
		Done:  "Created the o3s home " + name,
		Steps: []Step{
			{Key: StepFiles, Name: "Write the home's files"},
			{Key: StepVM, Name: "Make the VM", Note: "its first start downloads its image and takes a few minutes"},
			{Key: StepHost, Name: "Start the host process"},
			{Key: StepStack, Name: "Ready the stack"},
		},
		Next: &NextStep{Label: "o3s cage ide", Note: "opens it in the cage", Command: Command{Args: []string{"cage", "ide"}}},
	}
	// Name the start at boot as the last step where the user chose it, and the step to offer where it waits
	if atBoot {
		p.Steps = append(p.Steps, Step{Key: StepBoot, Name: "Start the home at boot", Why: "the user's manager runs from login"})
		p.Wait = &NextStep{Note: "lets the home start before anyone logs in", Command: Command{Args: []string{"autostart", "enable"}, Terminal: true}}
	}
	return p
}

// The update's view marks every part with a newer version, each with what changes.
func TestTheUpdateViewMarksEveryNewerPart(t *testing.T) {
	q, _ := Next(aHome, Answers{}.With("do", []string{"update"}))

	tab := q.Tabs[0]
	// Require every part marked with what changes
	if !tab.Multi || !cmp.Equal([]string{CLI, Image, toolPkg}, tab.Marked) || tab.Options[0].Columns[0].Value != fixture.Version+" -> "+fixture.NewerVersion {
		t.Errorf("update tab = %+v", tab)
	}
}

// A home whose VM a machine home runs offers only the features in its update, since it runs neither a cli to replace
// nor a stack.
func TestABrowserHomesUpdateOffersItsFeaturesAlone(t *testing.T) {
	h := aHome
	h.OnMachine, h.Stack = true, nil

	q, _ := Next(h, Answers{}.With("do", []string{"update"}))

	// Require the features alone, each marked
	if tab := q.Tabs[0]; !cmp.Equal([]string{toolPkg}, tab.Marked) || len(tab.Options) != 1 {
		t.Errorf("update tab = %+v", tab)
	}
}

// A project's removal names the project and the folder that goes, and asks for the name typed back.
func TestAProjectsRemovalNamesWhatGoes(t *testing.T) {
	asked, _ := walk(t, aHome, []string{"project"}, []string{"Projects", "github.com/" + fixture.Repo}, []string{remove}, []string{yes, fixture.Repo})

	got := asked[3]

	// Require the project and its folder
	if want := []Row{{Label: "Project", Value: fixture.Repo}, {Label: "Folder", Value: project.Dir + "/github.com/" + fixture.Repo}}; !cmp.Equal(want, got.Rows) {
		t.Errorf("rows = %v, want %v", got.Rows, want)
	}
	// Require the removal to ask for the name typed back
	if got.Action.Verb != "Remove" || got.Action.Typed != fixture.Repo {
		t.Errorf("action = %+v, want a removal that asks for %s", got.Action, fixture.Repo)
	}
}

// A host shows the same row piped and in its view: ports, when it closes, its secret with whether it holds its
// value, and who needs it.
func TestHostRowShowsAHostTheSameEverywhere(t *testing.T) {
	signedIn := config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.SignIn}}, NeededBy: config.NeededBy{Run: []string{"user"}}}
	tests := []struct {
		host  config.Host
		value status.Word
		want  []Cell
	}{
		{aHome.Hosts[0], status.Set, []Cell{{Value: bothPorts}, {Value: "for good"}, {Value: none}, {Value: "user"}}},
		{aHome.Hosts[1], status.Waiting, []Cell{{Value: port}, {Value: "for good"}, {Value: fixture.Secret, State: "waiting"}, {Value: "user"}}},
		{aHome.Hosts[2], status.Set, []Cell{{Value: port}, {State: status.Expired}, {Value: none}, {Value: "user"}}},
		{config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, Expires: fixture.InAnHourText, NeededBy: config.NeededBy{Run: []string{"user"}}}, status.Set, []Cell{{Value: port}, {Value: "in 1h"}, {Value: none}, {Value: "user"}}},
		{signedIn, "", []Cell{{Value: port}, {Value: "for good"}, {Value: fixture.SignIn}, {Value: "user"}}},
	}
	// Check every host
	for _, tt := range tests {
		// Report a row that differs
		if diff := cmp.Diff(tt.want, HostRow(tt.host, tt.value, fixture.Now)); diff != "" {
			t.Errorf("HostRow(%s) (-want +got):\n%s", tt.host.Name, diff)
		}
	}
}

// Binding a new secret offers every host with the secret it carries, with whether it holds its value, and when it
// closes.
func TestBindingASecretShowsEachHostsSecretAndClosing(t *testing.T) {
	a := Answers{}.With("do", []string{"credential"}).With("view", []string{"Secrets", add}).With("name", []string{fixture.NewSecret}).With("value", []string{fixture.SecretValue}).With("bind", []string{yes})

	q, _ := Next(aHome, a)

	want := [][]Cell{
		{{Value: none}, {Value: "for good"}},
		{{Value: fixture.Secret, State: status.Waiting}, {Value: "for good"}},
		{{Value: none}, {State: status.Expired}},
		{{Value: none}, {Value: "for good"}},
	}
	got := make([][]Cell, len(q.Options))
	// Take the cells of every host offered
	for i, o := range q.Options {
		got[i] = o.Columns
	}
	// Require the secret, then the closing, of every host
	if diff := cmp.Diff(want, got); q.Key != "host" || diff != "" {
		t.Errorf("%s cells (-want +got):\n%s", q.Key, diff)
	}
}

// An installed feature shows the same row piped and in its view: its tag free of a colon, its store, and the hosts
// that name it among their reasons, or none.
func TestInstalledRowShowsAFeatureTheSameEverywhere(t *testing.T) {
	pkg := fixture.Store + "/" + fixture.Feature
	hosts := []config.Host{{Name: fixture.Host, NeededBy: config.NeededBy{Run: []string{pkg}}}, {Name: fixture.OtherHost, NeededBy: config.NeededBy{Run: []string{"user"}}}, {Name: fixture.ThirdHost, NeededBy: config.NeededBy{Run: []string{pkg, "user"}}}}
	tests := []struct {
		hosts []config.Host
		want  []Cell
	}{
		{hosts, []Cell{{Value: fixture.Major}, {Value: fixture.Store}, {Value: fixture.Host + ", " + fixture.ThirdHost}}},
		{nil, []Cell{{Value: fixture.Major}, {Value: fixture.Store}, {Value: none}}},
	}
	// Check every set of hosts
	for _, tt := range tests {
		// Report a row that differs
		if diff := cmp.Diff(tt.want, InstalledRow(Installed{Package: pkg, Tag: fixture.Major}, tt.hosts)); diff != "" {
			t.Errorf("InstalledRow(%d hosts) (-want +got):\n%s", len(tt.hosts), diff)
		}
	}
}

// A feature option shows the same row piped and in its view: the value the feature sets, none where it leaves the
// value empty, and its default.
func TestOptionRowShowsAnOptionTheSameEverywhere(t *testing.T) {
	o := FeatureOption{Name: "version", Type: "string", Default: fixture.FloatingTag}
	tests := []struct {
		value string
		want  []Cell
	}{
		{fixture.MinorTag, []Cell{{Value: fixture.MinorTag}, {Value: fixture.FloatingTag}}},
		{"", []Cell{{Value: none}, {Value: fixture.FloatingTag}}},
	}
	// Check every value
	for _, tt := range tests {
		// Report a row that differs
		if diff := cmp.Diff(tt.want, OptionRow(o, tt.value)); diff != "" {
			t.Errorf("OptionRow(%q) (-want +got):\n%s", tt.value, diff)
		}
	}
}

// A secret's value is set, or waiting for one, piped and in its view alike.
func TestSecretStateIsSetOrWaiting(t *testing.T) {
	// Report a state other than set and waiting
	if SecretState(true) != status.Set || SecretState(false) != status.Waiting {
		t.Errorf("SecretState() = %q, %q, want set and waiting", SecretState(true), SecretState(false))
	}
}

// A secret the hosts leave out shows none as its hosts, in place of a blank, and an end the home leaves unnamed reads
// as unnamed, never as none.
func TestSecretRowShowsNoneForASecretNoHostCarries(t *testing.T) {
	row := SecretRow(Secret{Name: fixture.Secret, Set: true}, nil, fixture.Now)

	// Require the hosts to read none and the end unnamed
	if diff := cmp.Diff([]Cell{{State: status.Set}, {Value: none}, {Value: unnamedEnd}}, row); diff != "" {
		t.Errorf("SecretRow (-want +got):\n%s", diff)
	}
}

// A secret's end reads as its day while it lies beyond the days o3s warns ahead, as the time left marked expiring
// within them, and as the day it came marked expired once it has come.
func TestSecretEndWarnsAheadOfTheEnd(t *testing.T) {
	tests := map[string]Cell{
		fixture.FarAheadText:   {Value: "on " + fixture.FarAhead.Format(time.DateOnly)},
		fixture.InAnHourText:   {Value: "in 1h", State: status.Expiring},
		fixture.LongAgoText:    {Value: "since " + fixture.LongAgo.Format(time.DateOnly), State: status.Expired},
		fixture.NowText:        {Value: "since " + fixture.Now.Format(time.DateOnly), State: status.Expired},
		"":                     {Value: unnamedEnd},
		fixture.InTwoHoursText: {Value: "in 2h", State: status.Expiring},
	}
	// Show every end
	for end, want := range tests {
		// Report an end shown otherwise
		if got := SecretEnd(end, fixture.Now); got != want {
			t.Errorf("SecretEnd(%q) = %+v, want %+v", end, got, want)
		}
	}
}

// A cell reads without a screen as its value, then its state's word.
func TestACellReadsPlainAsItsValueThenItsWord(t *testing.T) {
	cells := []Cell{{Value: fixture.Secret, State: "waiting"}, {State: status.Set}, {Value: none}}

	plain := Plain(cells)

	// Require the value followed by the word, the word alone, and the value alone
	if diff := cmp.Diff([]string{fixture.Secret + " waiting", "set", none}, plain); diff != "" {
		t.Errorf("Plain (-want +got):\n%s", diff)
	}
}

// aVMHome is a home whose stack runs in its VM, the VM in the state given, its files kept on this machine.
func aVMHome(state vmstate.State) Home {
	return Home{Dir: aHome.Dir, Name: fixture.HomeName, Exists: true, VM: state, Stack: []Fact{{Label: "VM", State: state.Word()}}, Lookup: fakeLookup{}}
}

// Every cage dialog ends in its command: the start, the stop, and the removal once confirmed, a shell in a running VM
// on the real terminal, and init for a VM it has yet to finish.
func TestEveryCageDialogEndsInItsCommand(t *testing.T) {
	dialogs{
		{"starting", [][]string{{"cage"}, {cageTab, start}, {yes}}, []string{"do", "view", ReviewKey}, []Command{{Args: []string{"cage", "start"}}}},
		{"removing", [][]string{{"cage"}, {cageTab, remove}, {yes}}, []string{"do", "view", ReviewKey}, []Command{{Args: []string{"cage", "rm", "--yes"}}}},
		{"collecting the logs", [][]string{{"cage"}, {logsTab, logs}}, []string{"do", "view"}, []Command{{Args: []string{"cage", "logs"}}}},
	}.check(t, aHome)

	// Check the dialogs of a home whose VM runs
	dialogs{
		{"a shell in the cage of a home in its VM, on the real terminal", [][]string{{"cage"}, {cageTab, shell}}, []string{"do", "view"}, []Command{{Args: []string{"cage", "shell"}, Terminal: true}}},
		{"stopping the VM", [][]string{{"cage"}, {cageTab, stop}, {yes}}, []string{"do", "view", ReviewKey}, []Command{{Args: []string{"cage", "stop"}}}},
		{"rebuilding the cage", [][]string{{"cage"}, {cageTab, rebuild}, {yes}}, []string{"do", "view", ReviewKey}, []Command{{Args: []string{"cage", "rebuild"}}}},
	}.check(t, aVMHome(vmstate.Running))

	// Check the removal of a home whose VM holds the projects, which takes the home's name typed back
	dialogs{
		{"removing the VM", [][]string{{"cage"}, {cageTab, remove}, {yes, fixture.HomeName}}, []string{"do", "view", ReviewKey}, []Command{{Args: []string{"cage", "rm", "--yes"}}}},
	}.check(t, aVMHome(vmstate.Stopped))

	// Check the dialogs of a home whose VM is yet to finish
	dialogs{
		{"finishing the VM", [][]string{{"cage"}, {cageTab, finish}}, []string{"do", "view"}, []Command{{Args: []string{"init", "--yes"}}}},
	}.check(t, aVMHome(vmstate.Unfinished))
}

// The cage view offers what applies where the cage stands, and removing it always.
func TestTheCageOffersWhatApplies(t *testing.T) {
	running := aHome
	running.Stack = []Fact{{Label: "Cage", State: status.Running}}
	tests := []struct {
		name string
		h    Home
		want []string
	}{
		{"a stopped stack", Home{Dir: aHome.Dir, Exists: true, Stack: []Fact{{Label: "Cage", State: status.Stopped}}}, []string{ide, shell, start, remove}},
		{"a running stack", running, []string{ide, shell, stop, rebuild, remove}},
		{"an unfinished VM", aVMHome(vmstate.Unfinished), []string{finish, remove}},
		{"a stopped VM", aVMHome(vmstate.Stopped), []string{start, remove}},
		{"a running VM", aVMHome(vmstate.Running), []string{shell, stop, rebuild, remove}},
	}
	// Check every state
	for _, tt := range tests {
		q, _ := Next(tt.h, Answers{}.With("do", []string{"cage"}))

		var got []string
		// Take every action offered
		for _, o := range q.Tabs[0].Options {
			got = append(got, o.Value)
		}
		// Report actions that differ
		if !cmp.Equal(tt.want, got) {
			t.Errorf("%s: actions = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A removal that loses data asks for the name of what goes typed back, the VM's projects with the home's name, and a
// removal that loses nothing takes its action alone.
func TestARemovalThatLosesDataAsksForTheNameTypedBack(t *testing.T) {
	tests := []struct {
		name string
		h    Home
		want string
	}{
		{"the cage of a home in its VM", aVMHome(vmstate.Stopped), fixture.HomeName},
		{"the cage of a home on this machine", aHome, ""},
	}
	// Check every home
	for _, tt := range tests {
		asked, _ := walk(t, tt.h, []string{"cage"}, []string{cageTab, remove}, []string{yes, tt.want})

		// Require the name typed back where the removal loses data, and none where it loses nothing
		if got := asked[2].Action.Typed; got != tt.want {
			t.Errorf("%s: typed = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// A removal takes its action alone where it loses nothing, and the name typed back besides where it loses data.
func TestARemovalRunsOnItsActionAndTheNameItLoses(t *testing.T) {
	tests := []struct {
		name   string
		review []string
		lost   string
		want   bool
	}{
		{"a removal that loses nothing, taken", []string{yes}, "", true},
		{"a removal that loses nothing, left", nil, "", false},
		{"a removal that loses data, taken with the name", []string{yes, fixture.HomeName}, fixture.HomeName, true},
		{"a removal that loses data, taken alone", []string{yes}, fixture.HomeName, false},
		{"a removal that loses data, taken with another name", []string{yes, fixture.OtherHomeName}, fixture.HomeName, false},
	}
	// Check every removal
	for _, tt := range tests {
		var a Answers
		// Take the review where the user answered it
		if tt.review != nil {
			a = a.With(ReviewKey, tt.review)
		}

		// Require the removal taken as the name it loses says
		if got := removes(a, tt.lost); got != tt.want {
			t.Errorf("%s: removes = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A removal that loses data holds its command until the name typed back matches.
func TestARemovalThatLosesDataHoldsUntilTheNameMatches(t *testing.T) {
	h := aVMHome(vmstate.Stopped)
	// Check the action alone and a name that differs
	for _, typed := range [][]string{{yes}, {yes, fixture.OtherHomeName}} {
		a := Answers{}.With("do", []string{"cage"}).With("view", []string{cageTab, remove}).With(ReviewKey, typed)

		// Require no command
		if got := Plan(h, a); got != nil {
			t.Errorf("plan with %v = %v, want none", typed, got)
		}
	}
}

// aBootHome is the home on a machine that starts homes at boot, started at boot or by hand as given.
func aBootHome(atBoot bool) Home {
	h := aHome
	h.Boots, h.AtBoot = true, atBoot
	return h
}

// The cage view names whether the home starts at boot or by hand, on a machine that starts homes at boot.
func TestTheCageNamesHowTheHomeStarts(t *testing.T) {
	tests := []struct {
		name string
		h    Home
		want string
	}{
		{"a home started at boot", aBootHome(true), "at boot"},
		{"a home started by hand", aBootHome(false), "by hand"},
	}
	// Check both starts
	for _, tt := range tests {
		q, _ := Next(tt.h, Answers{}.With("do", []string{"cage"}))

		// Require the start among the facts
		if !slices.Contains(q.Tabs[0].Facts, Fact{Label: "Starts", Value: tt.want}) {
			t.Errorf("%s: facts = %v, want Starts %s", tt.name, q.Tabs[0].Facts, tt.want)
		}
	}
}

// The cage view offers to switch the home's start at boot: on for a home started by hand, off for one started at boot.
func TestTheCageOffersToSwitchTheStartAtBoot(t *testing.T) {
	tests := []struct {
		name string
		h    Home
		want Option
	}{
		{"a home started by hand", aBootHome(false), Option{Value: autostart, Label: "Start at boot"}},
		{"a home started at boot", aBootHome(true), Option{Value: autostart, Label: "Start by hand"}},
	}
	// Check both starts
	for _, tt := range tests {
		q, _ := Next(tt.h, Answers{}.With("do", []string{"cage"}))

		// Require the switch among the actions
		if !slices.ContainsFunc(q.Tabs[0].Options, func(o Option) bool { return o.Value == tt.want.Value && o.Label == tt.want.Label }) {
			t.Errorf("%s: actions = %v, want %v", tt.name, q.Tabs[0].Options, tt.want)
		}
	}
}

// A machine whose homes start at the user's login alone keeps the start at boot out of the cage view.
func TestTheCageLeavesOutTheStartAtBootWhereTheMachineStartsNoHomeAtBoot(t *testing.T) {
	q, _ := Next(aHome, Answers{}.With("do", []string{"cage"}))

	// Require no fact of the start
	if slices.ContainsFunc(q.Tabs[0].Facts, func(f Fact) bool { return f.Label == "Starts" }) {
		t.Errorf("facts = %v, want no start", q.Tabs[0].Facts)
	}
	// Require no switch of the start
	if slices.ContainsFunc(q.Tabs[0].Options, func(o Option) bool { return o.Value == autostart }) {
		t.Errorf("actions = %v, want no switch", q.Tabs[0].Options)
	}
}

// switched is the one command switching a home's start leads to once its review is taken.
func switched(t *testing.T, h Home) Command {
	t.Helper()
	plan := Plan(h, Answers{}.With("do", []string{"cage"}).With("view", []string{cageTab, autostart}).With(ReviewKey, []string{yes}))
	// Stop at a plan other than one command in steps
	if len(plan) != 1 || plan[0].Progress == nil || len(plan[0].Progress.Steps) != 1 {
		t.Fatalf("plan = %+v, want one command in one step", plan)
	}
	return plan[0]
}

// Switching the start ends in autostart once the review is taken, quiet and ticking off the start it turns to: enable
// for a home started by hand, naming its step, and disable for one started at boot.
func TestSwitchingTheStartAtBootEndsInAutostart(t *testing.T) {
	tests := []struct {
		name string
		h    Home
		args []string
		step string
	}{
		{"starting at boot", aBootHome(false), []string{"autostart", "enable", StepsFlag}, "Start at boot"},
		{"starting by hand", aBootHome(true), []string{"autostart", "disable"}, "Start by hand"},
	}
	// Check both switches
	for _, tt := range tests {
		c := switched(t, tt.h)

		// Require the command, quiet, with the start it turns to as its step
		if !cmp.Equal(tt.args, c.Args) || !c.Quiet || c.Progress.Steps[0].Name != tt.step || c.Progress.Next != nil {
			t.Errorf("%s: command = %+v, progress %+v", tt.name, c, *c.Progress)
		}
	}
}

// Starting at boot keeps for its step what it waits on where the command reports the wait, and the administrator's
// step to offer then, which runs on the real terminal.
func TestStartingAtBootOffersTheAdministratorsStepWhereItWaits(t *testing.T) {
	c := switched(t, aBootHome(false))

	wantStep := Step{Key: StepBoot, Name: "Start at boot", Why: "the user's manager runs from login"}
	wantWait := NextStep{Note: "lets the home start before anyone logs in", Command: Command{Args: []string{"autostart", "enable"}, Terminal: true}}
	// Require what the step waits on, and the administrator's step to offer then
	if diff := cmp.Diff([]any{wantStep, &wantWait}, []any{c.Progress.Steps[0], c.Progress.Wait}); diff != "" {
		t.Errorf("progress (-want +got):\n%s", diff)
	}
}

// A wait line names the step that waits and the step to take, which reads back from it.
func TestAWaitLineReadsBack(t *testing.T) {
	key, label, ok := WaitOf(WaitLine(StepBoot, fixture.Message))

	// Require the step and the label back
	if !ok || key != StepBoot || label != fixture.Message {
		t.Errorf("WaitOf() = %q, %q, %v", key, label, ok)
	}
}

// Beside a home in its VM, the home shows the cage with the VM's state and every part that works on the home, the
// projects among them. The removal names the VM's disks and the home's files.
func TestAHomeInItsVMOffersItsCageAndItsFiles(t *testing.T) {
	h := aVMHome(vmstate.Running)

	q, _ := Next(h, nil)
	asked, _ := walk(t, h, []string{"cage"}, []string{cageTab, remove}, []string{yes, fixture.HomeName})

	// Require every part's tab and the cage on the home tab
	if want := []string{homeTab, hostsTab, secretsTab, toolsTab, projectsTab, activityTab}; !cmp.Equal(want, tabNames(q)) || !slices.Contains(optionValues(q.Tabs[0].Options), "cage") {
		t.Errorf("home = tabs %v, first rows %v, want %v with the cage", tabNames(q), optionValues(q.Tabs[0].Options), want)
	}
	want := []Row{{Label: "Goes", Value: "the VM and its disks, with the projects inside"}, {Label: "Goes", Value: "the home's files"}}
	// Require the removal to name the VM's disks and the home's files
	if diff := cmp.Diff(want, asked[2].Rows); diff != "" {
		t.Errorf("removal (-want +got):\n%s", diff)
	}
}

// Allowing hosts reviews each value on its own row, each row editing the question that gave it.
func TestAllowingHostsReviewsEachValueOnItsRow(t *testing.T) {
	a := Answers{}.With("hosts", []string{fixture.NewHost + " " + fixture.OtherWildcard}).With("ports", []string{port}).With("for", []string{"1h"}).With("secret", []string{fixture.Secret}).With("carry", []string{request}).With("inject", []string{"header"})

	q := allowReview(aHome, a, []string{fixture.NewHost, fixture.OtherWildcard})

	// Require the hosts, the ports, the time and the secret on their rows
	want := []Row{
		{Label: "Hosts", Value: fixture.NewHost + ", " + fixture.OtherWildcard, Edit: "hosts"},
		{Label: "Ports", Value: port, Edit: "ports"},
		{Label: "Closes", Value: "in 1 hour", Edit: "for"},
		{Label: "Secret", Value: fixture.Secret + " in the header", State: status.Waiting, Edit: "secret"},
	}
	// Report rows that differ
	if diff := cmp.Diff(want, q.Rows); diff != "" || q.Action.Verb != "Allow" {
		t.Errorf("rows (-want +got):\n%s\naction %+v", diff, q.Action)
	}
}

// The sites of a request leave the client certificate out, as a host takes the certificate alone.
func TestTheSitesOfARequestLeaveTheClientCertificateOut(t *testing.T) {
	answers := [][]string{{"firewall"}, {"Allowed", fixture.Host}, {changeSecret}, {fixture.OtherSecret}, {request}, {"header"}, {yes}}

	asked, _ := walk(t, aHome, answers...)

	sites := asked[5]
	// Require the sites asked without the client certificate
	if sites.Key != "inject" || slices.ContainsFunc(sites.Options, func(o Option) bool { return o.Value == config.Cert }) {
		t.Errorf("sites = %+v, want the sites of a request alone", sites)
	}
}

// Allowing a host whose secret goes as the client certificate names it so, as the certificate fills no site of a
// request.
func TestAllowingNamesTheClientCertificate(t *testing.T) {
	a := Answers{}.With("ports", []string{port}).With("secret", []string{fixture.Secret}).With("carry", []string{config.Cert})

	q := allowReview(aHome, a, []string{fixture.NewHost})

	// Require the secret named as the client certificate
	if got := q.Rows[3].Value; got != fixture.Secret+" as the client certificate" {
		t.Errorf("secret row = %q, want %q", got, fixture.Secret+" as the client certificate")
	}
}

// Right after the isolation init reviews the new home, its name and its start at boot on rows that hold their
// defaults, each row asking its question where the user edits it: the name starting as the one the menu offers and
// turning away a name outside the rules or one a home on this machine goes by, and the start at boot left at no.
func TestInitReviewsTheDefaultsRightAfterTheIsolation(t *testing.T) {
	h := Home{Name: fixture.HomeName, Homes: []string{homes.Default}, Boots: true}

	q, _ := Next(h, Answers{}.With("do", []string{"init"}).With("where", []string{InVM}))

	want := []Row{{Label: "Isolation", Value: "VM", Edit: "where"}, {Label: "Name", Value: fixture.HomeName, Edit: "homeName"}, {Label: "Start at boot", Value: "No", Edit: "boot"}}
	// Require the review with the defaults on rows the user edits
	if diff := cmp.Diff(want, q.Rows, cmpopts.IgnoreFields(Row{}, "Question")); q.Key != ReviewKey || diff != "" {
		t.Fatalf("question %q rows (-want +got):\n%s", q.Key, diff)
	}
	name, boot := q.Rows[1].Question, q.Rows[2].Question
	// Require the isolation edited by its answer, and the name and the start at boot by questions of their own
	if q.Rows[0].Question != nil || name == nil || boot == nil {
		t.Fatalf("row questions = %v %v %v, want none, then the name's and the start at boot's", q.Rows[0].Question, name, boot)
	}
	// Require the name's question offering the folder's name
	if name.Key != "homeName" || name.Kind != Input || !slices.Equal(name.Default, []string{fixture.HomeName}) {
		t.Errorf("name question = %q %v %v, want homeName offering %q", name.Key, name.Kind, name.Default, fixture.HomeName)
	}
	// Require a free name taken quietly
	if says, err := name.Check(fixture.HomeName); err != nil || says != "" {
		t.Errorf("Check(%q) = %q, %v, want it taken quietly", fixture.HomeName, says, err)
	}
	// Require a name a home goes by turned away, naming it
	if _, err := name.Check(homes.Default); err == nil || !strings.Contains(err.Error(), homes.Default) {
		t.Errorf("Check(%q) = %v, want it turned away by name", homes.Default, err)
	}
	// Require a name outside the rules turned away
	if _, err := name.Check("Not A Name"); err == nil {
		t.Error("Check(\"Not A Name\") = nil, want it turned away")
	}
	// Require the start at boot asked as a confirmation left at no
	if boot.Key != "boot" || boot.Kind != Confirm || boot.Title != "Start the home at boot?" || !slices.Equal(boot.Default, []string{"no"}) {
		t.Errorf("boot question = %q %v %q %v, want boot asked as a confirmation left at no", boot.Key, boot.Kind, boot.Title, boot.Default)
	}
}

// Where a new home runs is asked first, offered with what this machine has for each place, the VM recommended, and the
// browser home recommended where the menu runs in the browser.
func TestInitOffersWhereANewHomeRuns(t *testing.T) {
	vm := []need.Need{{Name: "/dev/kvm", Met: true, Says: "KVM open to you"}}
	tests := []struct {
		name        string
		h           Home
		values      []string
		recommended string
	}{
		{"on a machine", Home{Name: fixture.HomeName, VMNeeds: vm}, []string{InVM, InProcess}, InVM},
		{"in the browser", Home{Name: fixture.HomeName, VMNeeds: vm, OnMachine: true}, []string{InVM, InProcess, InBrowser}, InBrowser},
	}
	// Check every place the menu runs in
	for _, tt := range tests {
		q, _ := Next(tt.h, Answers{}.With("do", []string{"init"}))

		var values, badged []string
		// Gather every place and the one the badge marks
		for _, o := range q.Options {
			values = append(values, o.Value)
			// Note the place the badge marks
			if o.Badge != "" {
				badged = append(badged, o.Value)
			}
		}
		// Require the places, the recommended one marked and the cursor on it
		if q.Kind != Checklist || !slices.Equal(values, tt.values) || !slices.Equal(badged, []string{tt.recommended}) || !slices.Equal(q.Default, []string{tt.recommended}) {
			t.Errorf("%s: places = %v marked %v from %v, want %v marked %s", tt.name, values, badged, q.Default, tt.values, tt.recommended)
		}
		// Require the VM's needs as the machine has them
		if !slices.Equal(q.Options[0].Needs, vm) {
			t.Errorf("%s: VM needs = %+v, want %+v", tt.name, q.Options[0].Needs, vm)
		}
	}
}

// A machine that keeps several homes asks which one the menu works on before anything else, and switches to it.
func TestTheMenuAsksWhichHomeAmongSeveral(t *testing.T) {
	h := Home{Homes: []string{fixture.HomeName, homes.Default}, Pick: true}

	q, _ := Next(h, Answers{})

	// Require every home offered
	if q.Key != "home" || len(q.Options) != 2 || q.Options[0].Value != fixture.HomeName || q.Options[1].Value != homes.Default {
		t.Fatalf("first question = %q %+v, want every home", q.Key, q.Options)
	}
	a := Answers{}.With("home", []string{fixture.HomeName})
	// Require the dialog done and the switch planned
	if _, done := Next(h, a); !done || !cmp.Equal(Plan(h, a), []Command{{Home: fixture.HomeName}}) {
		t.Errorf("after the pick = %v, plan %+v, want done switching to %s", done, Plan(h, a), fixture.HomeName)
	}
	// Require a dialog that starts at a group to skip the question
	if q, _ := Next(h, Open("init")); q.Key != "where" {
		t.Errorf("init among several asks %q first, want where", q.Key)
	}
}

// The review says how the new home runs, with its isolation, its name and its start at boot on rows the user edits,
// the browser's without a start at boot, and creates it.
func TestInitReviewsTheNewHome(t *testing.T) {
	want := map[string][2]string{
		InVM:      {"VM", "The home runs its cage inside its own VM."},
		InProcess: {"Process", "The home runs its cage on this machine's kernel."},
		InBrowser: {"Browser", "The home keeps its files in the browser and leaves its cage to a machine."},
	}
	// Check every place
	for where, place := range want {
		q, _ := Next(Home{Name: homes.Default, OnMachine: true, Boots: true}, Answers{}.With("do", []string{"init"}).With("where", []string{where}).With("homeName", []string{fixture.HomeName}))

		rows := []Row{{Label: "Isolation", Value: place[0], Edit: "where"}, {Label: "Name", Value: fixture.HomeName, Edit: "homeName"}}
		// Show the start at boot where the home starts on this machine
		if where != InBrowser {
			rows = append(rows, Row{Label: "Start at boot", Value: "No", Edit: "boot"})
		}
		want := review("Create the home?", place[1], rows, Action{Verb: "Create", Note: "makes the home"})
		// Report a review that differs
		if diff := cmp.Diff(want, q, cmpopts.IgnoreFields(Row{}, "Question")); diff != "" {
			t.Errorf("%s: review (-want +got):\n%s", where, diff)
		}
	}
}

// The review shows a new home's start at boot on a row the user edits.
func TestInitReviewsTheStartAtBoot(t *testing.T) {
	a := Answers{}.With("do", []string{"init"}).With("where", []string{InVM}).With("homeName", []string{fixture.HomeName}).With("boot", []string{yes})

	q, _ := Next(Home{Name: homes.Default, Boots: true}, a)

	// Require the start at boot on its own row
	if want := []Row{{Label: "Isolation", Value: "VM", Edit: "where"}, {Label: "Name", Value: fixture.HomeName, Edit: "homeName"}, {Label: "Start at boot", Value: "Yes", Edit: "boot"}}; !cmp.Equal(q.Rows, want, cmpopts.IgnoreFields(Row{}, "Question")) {
		t.Errorf("rows = %+v, want %+v", q.Rows, want)
	}
}

// A home whose VM a machine runs offers no cage, which that machine runs, so no step of the VM shows.
func TestAHomeOnAMachineOffersNoCage(t *testing.T) {
	h := Home{Name: fixture.HomeName, Dir: aHome.Dir, Exists: true, OnMachine: true, Lookup: fakeLookup{}}

	q, _ := Next(h, nil)

	// Report a cage on the home tab
	if rows := optionValues(q.Tabs[0].Options); slices.Contains(rows, "cage") {
		t.Errorf("home tab = %v, want no cage", rows)
	}
}

// The line a command prints as it starts a step reads back as that step, and any other line as none.
func TestAStepsLineReadsBackAsItsStep(t *testing.T) {
	line := StepLine(StepVM)

	key, isStep := StepOf(line)
	_, otherIsStep := StepOf(fixture.Message)

	// Require the step back from its line alone
	if !isStep || key != StepVM || otherIsStep {
		t.Errorf("StepOf(%q) = %q %v, StepOf(%q) = %v, want %q true and false", line, key, isStep, fixture.Message, otherIsStep, StepVM)
	}
}
