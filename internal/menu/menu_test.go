package menu

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/need"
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
		{Name: fixture.Subdomain, Ports: []int{fixture.Port}, Secret: fixture.Secret, Inject: []string{"header", "body"}, NeededBy: config.NeededBy{Run: []string{"user"}}},
		{Name: fixture.ThirdHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}, Expires: fixture.LongAgoText},
		{Name: fixture.OtherHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{fixture.Store + "/" + fixture.Feature, "user"}}},
	},
	Secrets:  []Secret{{Name: fixture.Secret, Set: false}, {Name: fixture.OtherSecret, Set: true}},
	Stores:   []string{fixture.Store},
	Projects: []string{"github.com/" + fixture.Repo},
	Stack:    []Fact{{Label: "Cage", Value: "running"}},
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

// The main menu of a home offers every group, each noting what it holds.
func TestTheMainMenuNotesWhatEachGroupHolds(t *testing.T) {
	q, _ := Next(aHome, nil)

	want := []Option{
		{Value: "cage", Note: "VM, stack and cage · running"},
		{Value: "feature", Note: "tools in the cage · 0 installed"},
		{Value: "firewall", Note: "hosts the cage reaches · 4 allowed"},
		{Value: "project", Note: "repositories in the workspace · 1"},
		{Value: "secret", Note: "values the proxy injects · 1 set · 1 waiting"},
		{Value: "update", Note: "the cli, the stack and the features"},
	}
	// Report entries that differ
	if diff := cmp.Diff(want, q.Options); diff != "" {
		t.Errorf("main menu (-want +got):\n%s", diff)
	}
}

// Outside a home the main menu offers what works there: making the home, and the secrets kept on the host.
func TestOutsideAHomeTheMainMenuOffersInit(t *testing.T) {
	q, _ := Next(Home{Dir: aHome.Dir}, nil)

	// Report entries that differ
	if got := []string{q.Options[0].Value, q.Options[1].Value}; len(q.Options) != 2 || !cmp.Equal([]string{"init", "secret"}, got) {
		t.Errorf("main menu = %v, want init and secret", q.Options)
	}
}

// The menu opens at the view of the group a command names, the stores at the feature view's Stores tab.
func TestOpenStartsAtTheGroupsView(t *testing.T) {
	got := []Answers{Open(), Open("firewall"), Open("feature", "store")}

	want := []Answers{nil, {{Key: "do", Values: []string{"firewall"}}}, {{Key: "do", Values: []string{"feature"}}, {Key: "tab", Values: []string{storesTab}}}}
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
	if diff := cmp.Diff([]string{bothPorts, "for good", "", "user"}, allowed.Options[1].Columns); diff != "" {
		t.Errorf("host columns (-want +got):\n%s", diff)
	}
	// Require the expired host to read as expired, and the key that prunes it
	if allowed.Options[3].Columns[1] != "expired" || len(allowed.Keys) != 1 || allowed.Keys[0].Value != prune {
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
			[]string{"do", "view", "hosts", "ports", "for", "secret", "apply"},
			[]Command{{Args: []string{"firewall", "add", fixture.NewHost, "--port", port, "--yes"}}},
		},
		{
			"two hosts on typed ports for a typed time with a new secret, its value given, in two sites",
			[][]string{{"firewall"}, {"Allowed", add}, {fixture.NewHost + " " + fixture.NextHost}, {typed}, {strconv.Itoa(fixture.OtherPort) + ", " + port}, {typed}, {fixture.Duration}, {fresh}, {fixture.NewSecret}, {value}, {request}, {"header", "body"}, {yes}},
			[]string{"do", "view", "hosts", "ports", "portsTyped", "for", "forTyped", "secret", "secretName", "value:" + fixture.NewSecret, "carry", "inject", "apply"},
			[]Command{
				{Args: []string{"secret", "add", fixture.NewSecret, "--no-bind-hint"}, Stdin: &value},
				{Args: []string{"firewall", "add", fixture.NewHost, fixture.NextHost, "--port", bothPorts, "--for", fixture.Duration, "--secret", fixture.NewSecret, "--inject", "header,body", "--yes"}},
			},
		},
		{
			"a host with a new secret left waiting",
			[][]string{{"firewall"}, {"Allowed", add}, {fixture.NewHost}, {port}, {always}, {fresh}, {fixture.NewSecret}, {""}, {request}, {"header"}, {yes}},
			[]string{"do", "view", "hosts", "ports", "for", "secret", "secretName", "value:" + fixture.NewSecret, "carry", "inject", "apply"},
			[]Command{{Args: []string{"firewall", "add", fixture.NewHost, "--port", port, "--secret", fixture.NewSecret, "--inject", "header", "--yes"}}},
		},
		{
			"a host's ports",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {changePorts}, {port}, {yes}},
			[]string{"do", "view", "action", "ports", "apply"},
			[]Command{{Args: []string{"firewall", "add", fixture.Host, "--port", port, "--yes"}}},
		},
		{
			"a host's end",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {changeEnd}, {"8h"}, {yes}},
			[]string{"do", "view", "action", "for", "apply"},
			[]Command{{Args: []string{"firewall", "add", fixture.Host, "--for", "8h", "--yes"}}},
		},
		{
			"a host opened for good again",
			[][]string{{"firewall"}, {"Allowed", fixture.ThirdHost}, {changeEnd}, {always}, {yes}},
			[]string{"do", "view", "action", "for", "apply"},
			[]Command{{Args: []string{"firewall", "add", fixture.ThirdHost, "--for", config.OpenForGood, "--yes"}}},
		},
		{
			"a host's secret taken off",
			[][]string{{"firewall"}, {"Allowed", fixture.Subdomain}, {changeSecret}, {none}, {yes}},
			[]string{"do", "view", "action", "secret", "apply"},
			[]Command{{Args: []string{"firewall", "add", fixture.Subdomain, "--secret", config.WithoutSecret, "--yes"}}},
		},
		{
			"a host's secret",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {changeSecret}, {fixture.OtherSecret}, {request}, {"header"}, {yes}},
			[]string{"do", "view", "action", "secret", "carry", "inject", "apply"},
			[]Command{{Args: []string{"firewall", "add", fixture.Host, "--secret", fixture.OtherSecret, "--inject", "header", "--yes"}}},
		},
		{
			"a host's secret shown as the client certificate, which asks no sites of a request",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {changeSecret}, {fixture.OtherSecret}, {config.Cert}, {yes}},
			[]string{"do", "view", "action", "secret", "carry", "apply"},
			[]Command{{Args: []string{"firewall", "add", fixture.Host, "--secret", fixture.OtherSecret, "--inject", config.Cert, "--yes"}}},
		},
		{
			"removing a host",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {remove}, {yes}},
			[]string{"do", "view", "action", "apply"},
			[]Command{{Args: []string{"firewall", "rm", fixture.Host, "--yes"}}},
		},
		{
			"declining the removal",
			[][]string{{"firewall"}, {"Allowed", fixture.Host}, {remove}, {"no"}},
			[]string{"do", "view", "action", "apply"},
			nil,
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
			[]string{"do", "view", "apply"},
			[]Command{{Args: []string{"firewall", "prune", "--yes"}}},
		},
	}.check(t, aHome)
}

// A host's detail shows its facts, and offers the removal for a host the user added.
func TestAHostsDetailShowsItsFacts(t *testing.T) {
	asked, _ := walk(t, aHome, []string{"firewall"}, []string{"Allowed", fixture.Host}, []string{back})

	got := asked[2]
	// Require the facts of the host
	if diff := cmp.Diff([]Fact{{"Ports", bothPorts}, {"Closes", "for good"}, {"Secret", "none"}, {"Needed by", "user"}}, got.Facts); diff != "" {
		t.Errorf("facts (-want +got):\n%s", diff)
	}
	// Require the removal among the actions, and Back last
	if n := len(got.Options); n != 5 || got.Options[3].Value != remove || got.Options[4].Value != back {
		t.Errorf("actions = %v", got.Options)
	}
}

// Removing a host a feature still needs names the feature that keeps it open.
func TestRemovingAHostNamesWhoKeepsItOpen(t *testing.T) {
	asked, _ := walk(t, aHome, []string{"firewall"}, []string{"Allowed", fixture.OtherHost}, []string{remove}, []string{"no"})

	// Require the feature named
	if want := "~ " + fixture.OtherHost + " stays open, still needed by " + fixture.Store + "/" + fixture.Feature; asked[3].Preview[0] != want {
		t.Errorf("preview = %v, want %q", asked[3].Preview, want)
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

	asked, _ := walk(t, h, []string{"firewall"}, []string{"Allowed", fixture.NewHost}, []string{remove}, []string{"no"})

	// Require the removal among the actions, and Back last
	if got := asked[2].Options; len(got) != 5 || got[3].Value != remove || got[4].Value != back {
		t.Errorf("actions = %v", got)
	}
	// Require the host named as gone
	if want := "- " + fixture.NewHost + ":" + port; asked[3].Preview[0] != want {
		t.Errorf("preview = %v, want %q", asked[3].Preview, want)
	}
}

// Removing a host o3s shares with a feature names the feature that keeps it open for the build.
func TestRemovingAHostO3sSharesNamesTheFeature(t *testing.T) {
	feature := fixture.Store + "/" + fixture.Feature
	h := aHomeWith(config.Host{Name: fixture.NewHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{feature, "o3s"}}})

	asked, _ := walk(t, h, []string{"firewall"}, []string{"Allowed", fixture.NewHost}, []string{remove}, []string{"no"})

	// Require the feature named for the build
	if want := "~ " + fixture.NewHost + " stays open, still needed by " + feature + " (build)"; asked[3].Preview[0] != want {
		t.Errorf("preview = %v, want %q", asked[3].Preview, want)
	}
}

// Every secret, project, cage, update and init dialog ends in the command lines the CLI runs for it.
func TestEveryOtherDialogEndsInItsCommand(t *testing.T) {
	value := fixture.SecretValue

	dialogs{
		{
			"a new secret bound to a host, into the sites chosen",
			[][]string{{"secret"}, {"Secrets", add}, {fixture.NewSecret}, {value}, {yes}, {fixture.Host}, {request}, {"header", "body"}, {yes}},
			[]string{"do", "view", "name", "value", "bind", "host", "carry", "inject", "apply"},
			[]Command{{Args: []string{"secret", "add", fixture.NewSecret, "--no-bind-hint"}, Stdin: &value}, {Args: []string{"firewall", "add", fixture.Host, "--secret", fixture.NewSecret, "--inject", "header,body", "--yes"}}},
		},
		{
			"a new secret bound to a host as the client certificate",
			[][]string{{"secret"}, {"Secrets", add}, {fixture.NewSecret}, {value}, {yes}, {fixture.Host}, {config.Cert}, {yes}},
			[]string{"do", "view", "name", "value", "bind", "host", "carry", "apply"},
			[]Command{{Args: []string{"secret", "add", fixture.NewSecret, "--no-bind-hint"}, Stdin: &value}, {Args: []string{"firewall", "add", fixture.Host, "--secret", fixture.NewSecret, "--inject", config.Cert, "--yes"}}},
		},
		{
			"a new secret stored and its binding declined",
			[][]string{{"secret"}, {"Secrets", add}, {fixture.NewSecret}, {value}, {yes}, {fixture.Subdomain}, {request}, {"header"}, {"no"}},
			[]string{"do", "view", "name", "value", "bind", "host", "carry", "inject", "apply"},
			[]Command{{Args: []string{"secret", "add", fixture.NewSecret, "--no-bind-hint"}, Stdin: &value}},
		},
		{
			"a new secret bound later",
			[][]string{{"secret"}, {"Secrets", add}, {fixture.NewSecret}, {value}, {notNow}},
			[]string{"do", "view", "name", "value", "bind"},
			[]Command{{Args: []string{"secret", "add", fixture.NewSecret, "--no-bind-hint"}, Stdin: &value}},
		},
		{
			"a value replacing the one a secret holds, confirmed",
			[][]string{{"secret"}, {"Secrets", fixture.OtherSecret}, {replaceValue}, {value}, {yes}},
			[]string{"do", "view", "action", "value", "apply"},
			[]Command{{Args: []string{"secret", "add", fixture.OtherSecret, "--no-bind-hint"}, Stdin: &value}},
		},
		{
			"a value replacing the one a secret holds, declined",
			[][]string{{"secret"}, {"Secrets", fixture.OtherSecret}, {replaceValue}, {value}, {"no"}},
			[]string{"do", "view", "action", "value", "apply"},
			nil,
		},
		{
			"a value for a secret a host carries",
			[][]string{{"secret"}, {"Secrets", fixture.Secret}, {setValue}, {value}},
			[]string{"do", "view", "action", "value"},
			[]Command{{Args: []string{"secret", "add", fixture.Secret, "--no-bind-hint"}, Stdin: &value}},
		},
		{
			"removing a secret's value",
			[][]string{{"secret"}, {"Secrets", fixture.OtherSecret}, {remove}, {yes}},
			[]string{"do", "view", "action", "apply"},
			[]Command{{Args: []string{"secret", "rm", fixture.OtherSecret, "--yes"}}},
		},
		{
			"two projects, the firewall opened first for the one it blocks",
			[][]string{{"project"}, {"Projects", add}, {fixture.Repo + " " + fixture.NestedRepo}, {yes}},
			[]string{"do", "view", "repos", "apply"},
			[]Command{{Args: []string{"firewall", "add", "github.com", "--port", strconv.Itoa(fixture.OtherPort), "--yes"}}, {Args: []string{"project", "add", fixture.Repo, fixture.NestedRepo}}},
		},
		{
			"a project the firewall blocks, its opening declined",
			[][]string{{"project"}, {"Projects", add}, {fixture.Repo}, {"no"}},
			[]string{"do", "view", "repos", "apply"},
			nil,
		},
		{
			"a project the firewall lets through",
			[][]string{{"project"}, {"Projects", add}, {fixture.NestedRepo}},
			[]string{"do", "view", "repos"},
			[]Command{{Args: []string{"project", "add", fixture.NestedRepo}}},
		},
		{
			"a new project",
			[][]string{{"project"}, {"Projects", create}, {fixture.Repo}},
			[]string{"do", "view", "repos"},
			[]Command{{Args: []string{"project", "create", fixture.Repo}}},
		},
		{
			"removing a project once its name is typed",
			[][]string{{"project"}, {"Projects", "github.com/" + fixture.Repo}, {remove}, {fixture.Repo}},
			[]string{"do", "view", "action", "typed"},
			[]Command{{Args: []string{"project", "rm", "github.com/" + fixture.Repo, "--yes"}}},
		},
		{
			"the shell, on the real terminal",
			[][]string{{"cage"}, {shell}},
			[]string{"do", "action"},
			[]Command{{Args: []string{"cage", "shell"}, Terminal: true}},
		},
		{
			"the marked parts of an update, the cli among them, opening the menu again on the new binary",
			[][]string{{"update"}, {"Update", CLI, "stack"}, {yes}},
			[]string{"do", "view", "apply"},
			[]Command{{Args: []string{"update", CLI, "stack", "--yes"}, Restart: true}},
		},
		{
			"the marked parts of an update without the cli",
			[][]string{{"update"}, {"Update", "stack"}, {yes}},
			[]string{"do", "view", "apply"},
			[]Command{{Args: []string{"update", "stack", "--yes"}}},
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
			"a new home inside its VM, after its name and its confirmation",
			[][]string{{"init"}, {fixture.HomeName}, {InVM}, {yes}},
			[]string{"do", "homeName", "where", "apply"},
			[]Command{{Args: []string{"init", "--yes", "--name", fixture.HomeName}}, {Home: fixture.HomeName}},
		},
		{
			"a new home on this machine's kernel, on the real terminal",
			[][]string{{"init"}, {fixture.HomeName}, {InProcess}, {yes}},
			[]string{"do", "homeName", "where", "apply"},
			[]Command{{Args: []string{"init", "--dangerously-skip-vm", "--name", fixture.HomeName}, Terminal: true}, {Home: fixture.HomeName}},
		},
		{
			"declining a new home",
			[][]string{{"init"}, {fixture.HomeName}, {InVM}, {"no"}},
			[]string{"do", "homeName", "where", "apply"},
			nil,
		},
	}.check(t, Home{Dir: aHome.Dir})

	// Check the dialogs outside a home on a machine that starts homes at boot
	dialogs{
		{
			"a new home inside its VM, started at boot",
			[][]string{{"init"}, {fixture.HomeName}, {InVM}, {yes}, {yes}},
			[]string{"do", "homeName", "where", "boot", "apply"},
			[]Command{{Args: []string{"init", "--yes", "--name", fixture.HomeName, "--start-at-boot"}}, {Home: fixture.HomeName}},
		},
		{
			"a new home on this machine's kernel, started at boot",
			[][]string{{"init"}, {fixture.HomeName}, {InProcess}, {yes}, {yes}},
			[]string{"do", "homeName", "where", "boot", "apply"},
			[]Command{{Args: []string{"init", "--dangerously-skip-vm", "--name", fixture.HomeName, "--start-at-boot"}, Terminal: true}, {Home: fixture.HomeName}},
		},
		{
			"a new home inside its VM, left to the user's start",
			[][]string{{"init"}, {fixture.HomeName}, {InVM}, {"no"}, {yes}},
			[]string{"do", "homeName", "where", "boot", "apply"},
			[]Command{{Args: []string{"init", "--yes", "--name", fixture.HomeName}}, {Home: fixture.HomeName}},
		},
	}.check(t, Home{Dir: aHome.Dir, Boots: true})
}

// The update's view marks every part with a newer version, each with what changes.
func TestTheUpdateViewMarksEveryNewerPart(t *testing.T) {
	q, _ := Next(aHome, Answers{}.With("do", []string{"update"}))

	tab := q.Tabs[0]
	// Require every part marked with what changes
	if !tab.Multi || !cmp.Equal([]string{CLI, Stack, toolPkg}, tab.Marked) || tab.Options[0].Columns[0] != fixture.Version+" -> "+fixture.NewerVersion {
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

// A project's removal holds the name typed back to the project's owner/name.
func TestAProjectsRemovalChecksTheTypedName(t *testing.T) {
	asked, cmds := walk(t, aHome, []string{"project"}, []string{"Projects", "github.com/" + fixture.Repo}, []string{remove}, []string{fixture.OtherRepo})

	// Require the name checked as it is typed
	if _, err := asked[3].Check(fixture.OtherRepo); err == nil {
		t.Errorf("Check(%s) = nil, want the name named", fixture.OtherRepo)
	}
	// Require every project kept for a name that differs
	if len(cmds) != 0 {
		t.Errorf("commands = %v, want none", cmds)
	}
}

// A host shows the same row piped and in its view: ports, when it closes, its secret marked while it waits,
// and who needs it.
func TestHostRowShowsAHostTheSameEverywhere(t *testing.T) {
	tests := []struct {
		host    config.Host
		waiting bool
		want    []string
	}{
		{aHome.Hosts[0], false, []string{bothPorts, "for good", "", "user"}},
		{aHome.Hosts[1], true, []string{port, "for good", fixture.Secret + " !", "user"}},
		{aHome.Hosts[2], false, []string{port, "expired", "", "user"}},
		{config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, Expires: fixture.InAnHourText, NeededBy: config.NeededBy{Run: []string{"user"}}}, false, []string{port, "in 1h", "", "user"}},
	}
	// Check every host
	for _, tt := range tests {
		// Report a row that differs
		if diff := cmp.Diff(tt.want, HostRow(tt.host, tt.waiting, fixture.Now)); diff != "" {
			t.Errorf("HostRow(%s) (-want +got):\n%s", tt.host.Name, diff)
		}
	}
}

// An installed feature shows the same row piped and in its view: its tag free of a colon, its store, and the hosts
// that name it among their reasons.
func TestInstalledRowShowsAFeatureTheSameEverywhere(t *testing.T) {
	pkg := fixture.Store + "/" + fixture.Feature
	hosts := []config.Host{{Name: fixture.Host, NeededBy: config.NeededBy{Run: []string{pkg}}}, {Name: fixture.OtherHost, NeededBy: config.NeededBy{Run: []string{"user"}}}, {Name: fixture.ThirdHost, NeededBy: config.NeededBy{Run: []string{pkg, "user"}}}}
	tests := []struct {
		hosts []config.Host
		want  []string
	}{
		{hosts, []string{fixture.Major, fixture.Store, fixture.Host + ", " + fixture.ThirdHost}},
		{nil, []string{fixture.Major, fixture.Store, ""}},
	}
	// Check every set of hosts
	for _, tt := range tests {
		// Report a row that differs
		if diff := cmp.Diff(tt.want, InstalledRow(Installed{Package: pkg, Tag: fixture.Major}, tt.hosts)); diff != "" {
			t.Errorf("InstalledRow(%d hosts) (-want +got):\n%s", len(tt.hosts), diff)
		}
	}
}

// A feature option shows the same row piped and in its view: the value the feature sets, a dash where it leaves the
// value empty, and its default.
func TestOptionRowShowsAnOptionTheSameEverywhere(t *testing.T) {
	o := FeatureOption{Name: "version", Type: "string", Default: fixture.FloatingTag}
	tests := []struct {
		value string
		want  []string
	}{
		{fixture.MinorTag, []string{fixture.MinorTag, fixture.FloatingTag}},
		{"", []string{"–", fixture.FloatingTag}},
	}
	// Check every value
	for _, tt := range tests {
		// Report a row that differs
		if diff := cmp.Diff(tt.want, OptionRow(o, tt.value)); diff != "" {
			t.Errorf("OptionRow(%q) (-want +got):\n%s", tt.value, diff)
		}
	}
}

// A secret's value reads as set or empty, piped and in its view alike.
func TestSecretStateReadsSetOrEmpty(t *testing.T) {
	// Report a state that reads otherwise
	if SecretState(true) != "set" || SecretState(false) != "empty" {
		t.Errorf("SecretState() = %q, %q, want set and empty", SecretState(true), SecretState(false))
	}
}

// aVMHome is a home whose stack runs in its VM, the VM in the state given, its files kept on this machine.
func aVMHome(state vmstate.State) Home {
	return Home{Dir: aHome.Dir, Exists: true, VM: state, Stack: []Fact{{Label: "VM", Value: string(state)}}, Lookup: fakeLookup{}}
}

// Every cage dialog ends in its command: the start, the stop, and the removal once confirmed, a shell in a running VM
// on the real terminal, and init for a VM it has yet to finish.
func TestEveryCageDialogEndsInItsCommand(t *testing.T) {
	dialogs{
		{"starting", [][]string{{"cage"}, {start}}, []string{"do", "action"}, []Command{{Args: []string{"cage", "start"}}}},
		{"removing", [][]string{{"cage"}, {remove}, {yes}}, []string{"do", "action", "apply"}, []Command{{Args: []string{"cage", "rm", "--yes"}}}},
		{"declining the removal", [][]string{{"cage"}, {remove}, {"no"}}, []string{"do", "action", "apply"}, nil},
	}.check(t, aHome)

	// Check the dialogs of a home whose VM runs
	dialogs{
		{"a shell in the cage of a home in its VM, on the real terminal", [][]string{{"cage"}, {shell}}, []string{"do", "action"}, []Command{{Args: []string{"cage", "shell"}, Terminal: true}}},
		{"stopping the VM", [][]string{{"cage"}, {stop}}, []string{"do", "action"}, []Command{{Args: []string{"cage", "stop"}}}},
	}.check(t, aVMHome(vmstate.Running))

	// Check the dialogs of a home whose VM is yet to finish
	dialogs{
		{"finishing the VM", [][]string{{"cage"}, {finish}}, []string{"do", "action"}, []Command{{Args: []string{"init", "--yes"}}}},
	}.check(t, aVMHome(vmstate.Unfinished))
}

// The cage view offers what applies where the cage stands, and removing it always.
func TestTheCageOffersWhatApplies(t *testing.T) {
	running := aHome
	running.Stack = []Fact{{Label: "Cage", Value: "running"}}
	tests := []struct {
		name string
		h    Home
		want []string
	}{
		{"a stopped stack", Home{Dir: aHome.Dir, Exists: true, Stack: []Fact{{Label: "Cage", Value: "stopped"}}}, []string{ide, shell, start, remove}},
		{"a running stack", running, []string{ide, shell, stop, remove}},
		{"an unfinished VM", aVMHome(vmstate.Unfinished), []string{finish, remove}},
		{"a stopped VM", aVMHome(vmstate.Stopped), []string{start, remove}},
		{"a running VM", aVMHome(vmstate.Running), []string{shell, stop, remove}},
	}
	// Check every state
	for _, tt := range tests {
		q, _ := Next(tt.h, Answers{}.With("do", []string{"cage"}))

		var got []string
		// Take every action offered
		for _, o := range q.Options {
			got = append(got, o.Value)
		}
		// Report actions that differ
		if !cmp.Equal(tt.want, got) {
			t.Errorf("%s: actions = %v, want %v", tt.name, got, tt.want)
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
		if !slices.Contains(q.Facts, Fact{Label: "Starts", Value: tt.want}) {
			t.Errorf("%s: facts = %v, want Starts %s", tt.name, q.Facts, tt.want)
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
		if !slices.Contains(q.Options, tt.want) {
			t.Errorf("%s: actions = %v, want %v", tt.name, q.Options, tt.want)
		}
	}
}

// A machine whose homes start at the user's login alone keeps the start at boot out of the cage view.
func TestTheCageLeavesOutTheStartAtBootWhereTheMachineStartsNoHomeAtBoot(t *testing.T) {
	q, _ := Next(aHome, Answers{}.With("do", []string{"cage"}))

	// Require no fact of the start
	if slices.ContainsFunc(q.Facts, func(f Fact) bool { return f.Label == "Starts" }) {
		t.Errorf("facts = %v, want no start", q.Facts)
	}
	// Require no switch of the start
	if slices.ContainsFunc(q.Options, func(o Option) bool { return o.Value == autostart }) {
		t.Errorf("actions = %v, want no switch", q.Options)
	}
}

// Switching the start at boot ends in autostart once confirmed, enable for a home started by hand and disable for
// one started at boot, its output kept on the screen.
func TestSwitchingTheStartAtBootEndsInAutostart(t *testing.T) {
	dialogs{
		{"starting at boot", [][]string{{"cage"}, {autostart}, {yes}}, []string{"do", "action", "apply"}, []Command{{Args: []string{"autostart", "enable"}}}},
		{"declining the start at boot", [][]string{{"cage"}, {autostart}, {"no"}}, []string{"do", "action", "apply"}, nil},
	}.check(t, aBootHome(false))

	// Check the dialogs of a home started at boot
	dialogs{
		{"starting by hand", [][]string{{"cage"}, {autostart}, {yes}}, []string{"do", "action", "apply"}, []Command{{Args: []string{"autostart", "disable"}}}},
	}.check(t, aBootHome(true))
}

// Beside a home in its VM, the main menu offers the cage with the VM's state and every group that works on the home,
// the projects among them. The removal names the VM's disks and the home's files.
func TestAHomeInItsVMOffersItsCageAndItsFiles(t *testing.T) {
	h := aVMHome(vmstate.Running)

	q, _ := Next(h, nil)
	asked, _ := walk(t, h, []string{"cage"}, []string{remove}, []string{"no"})

	var got []string
	// Take every group offered
	for _, o := range q.Options {
		got = append(got, o.Value)
	}
	// Require every group but init
	if want := []string{"cage", "feature", "firewall", "project", "secret", "update"}; !cmp.Equal(want, got) {
		t.Errorf("main menu = %v, want %v", got, want)
	}
	// Require the cage's note to carry the VM's state
	if q.Options[0].Note != "VM, stack and cage · running" {
		t.Errorf("cage note = %q", q.Options[0].Note)
	}
	want := []string{"- the VM and its disks, with the projects inside", "- the home's files"}
	// Require the removal to name the VM's disks and the home's files
	if diff := cmp.Diff(want, asked[2].Preview[:2]); diff != "" {
		t.Errorf("removal (-want +got):\n%s", diff)
	}
}

// Allowing several hosts lines up what each gets after its name and ports, so the preview reads as columns.
func TestAllowLinesLineUp(t *testing.T) {
	a := Answers{}.With("ports", []string{port}).With("for", []string{"1h"}).With("secret", []string{fixture.Secret}).With("inject", []string{"header"})

	lines := allowLines(aHome, a, []string{fixture.NewHost, fixture.OtherWildcard})

	// Require what follows each host to start at the same column
	if at := strings.Index(lines[0], "   closes"); at < 0 || at != strings.Index(lines[1], "   closes") {
		t.Errorf("allowLines =\n%s", strings.Join(lines, "\n"))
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
func TestAllowLinesNameTheClientCertificate(t *testing.T) {
	a := Answers{}.With("ports", []string{port}).With("secret", []string{fixture.Secret}).With("carry", []string{config.Cert})

	lines := allowLines(aHome, a, []string{fixture.NewHost})

	// Require the secret named as the client certificate
	if !strings.HasSuffix(lines[0], fixture.Secret+" as the client certificate") {
		t.Errorf("allowLines = %q, want it to end in %q", lines[0], fixture.Secret+" as the client certificate")
	}
}

// A new home's name starts as the one the menu offers, and turns away a name outside the rules or one a home on this
// machine goes by.
func TestInitAsksANewHomesName(t *testing.T) {
	h := Home{Name: fixture.HomeName, Homes: []string{homes.Default}}

	q, _ := Next(h, Answers{}.With("do", []string{"init"}))

	// Require the offered name
	if q.Key != "homeName" || q.Kind != Input || !slices.Equal(q.Default, []string{fixture.HomeName}) {
		t.Fatalf("first question = %q %v %v, want homeName offering %q", q.Key, q.Kind, q.Default, fixture.HomeName)
	}
	// Require a free name taken quietly
	if says, err := q.Check(fixture.HomeName); err != nil || says != "" {
		t.Errorf("Check(%q) = %q, %v, want it taken quietly", fixture.HomeName, says, err)
	}
	// Require a name a home goes by turned away, naming it
	if _, err := q.Check(homes.Default); err == nil || !strings.Contains(err.Error(), homes.Default) {
		t.Errorf("Check(%q) = %v, want it turned away by name", homes.Default, err)
	}
	// Require a name outside the rules turned away
	if _, err := q.Check("Not A Name"); err == nil {
		t.Error("Check(\"Not A Name\") = nil, want it turned away")
	}
}

// Where a new home runs is offered with what this machine has for each place, the VM recommended, and the browser home
// recommended where the menu runs in the browser.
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
		q, _ := Next(tt.h, Answers{}.With("do", []string{"init"}).With("homeName", []string{fixture.HomeName}))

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
	if q, _ := Next(h, Open("init")); q.Key != "homeName" {
		t.Errorf("init among several asks %q first, want homeName", q.Key)
	}
}

// The confirmation names the new home and where it runs.
func TestInitNamesWhereTheNewHomeRuns(t *testing.T) {
	want := map[string]string{
		InVM:      "Creates the o3s home " + fixture.HomeName + ", inside its own VM",
		InProcess: "Creates the o3s home " + fixture.HomeName + ", on this machine's kernel",
		InBrowser: "Creates the o3s home " + fixture.HomeName + ", its files kept here and its VM left to a machine home",
	}
	// Check every place
	for where, summary := range want {
		q, _ := Next(Home{Name: homes.Default}, Answers{}.With("do", []string{"init"}).With("homeName", []string{fixture.HomeName}).With("where", []string{where}))

		// Report a summary that differs
		if q.Summary != summary {
			t.Errorf("%s: summary = %q, want %q", where, q.Summary, summary)
		}
	}
}

// A machine that starts homes at boot asks whether a new home starts at boot, the answer left at no.
func TestInitAsksWhetherANewHomeStartsAtBoot(t *testing.T) {
	h := Home{Name: fixture.HomeName, Boots: true}

	q, _ := Next(h, Answers{}.With("do", []string{"init"}).With("homeName", []string{fixture.HomeName}).With("where", []string{InVM}))

	// Require the question, its answer left at no
	if q.Key != "boot" || q.Kind != Confirm || q.Title != "Start this home at boot?" || !slices.Equal(q.Default, []string{"no"}) {
		t.Errorf("question after the place = %q %v %q %v, want boot asked as a confirmation left at no", q.Key, q.Kind, q.Title, q.Default)
	}
}

// The confirmation names a new home's start at boot.
func TestInitNamesTheStartAtBoot(t *testing.T) {
	a := Answers{}.With("do", []string{"init"}).With("homeName", []string{fixture.HomeName}).With("where", []string{InVM}).With("boot", []string{yes})

	q, _ := Next(Home{Name: homes.Default, Boots: true}, a)

	// Require the summary to name the start at boot
	if want := "Creates the o3s home " + fixture.HomeName + ", inside its own VM, started at boot"; q.Summary != want {
		t.Errorf("summary = %q, want %q", q.Summary, want)
	}
}

// A home whose VM a machine runs offers no cage, which that machine runs, so no step of the VM shows.
func TestAHomeOnAMachineOffersNoCage(t *testing.T) {
	h := Home{Name: fixture.HomeName, Dir: aHome.Dir, Exists: true, OnMachine: true, Lookup: fakeLookup{}}

	q, _ := Next(h, nil)

	// Report a cage among the groups
	for _, o := range q.Options {
		// Name the cage where it shows
		if o.Value == "cage" {
			t.Errorf("main menu = %v, want no cage", q.Options)
		}
	}
}
