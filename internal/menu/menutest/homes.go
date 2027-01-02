// Package menutest holds the homes the menu's tests run on and walks every path of the menu through them, the way
// registrytest raises a registry for the registry's tests.
package menutest

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// Dir is the folder every home of the tests lives in.
const Dir = fixture.HomeDir

// Tool is the package of the feature the store offers with options, a secret and hosts.
const Tool = fixture.Store + "/" + fixture.Feature

// Other is the package of the plain second feature the store offers.
const Other = fixture.Store + "/" + fixture.OtherFeature

// Home is a named home the menu runs on.
type Home struct {
	Name string
	Home menu.Home
}

// Homes are every home the menu runs on in the tests: outside a home, a full home with its stack running and started
// by hand or stopped and started at boot, an empty one on a machine that starts no home at boot, a home in its VM in
// every state, and a home whose files alone live where the menu runs, before and after it stands.
func Homes() []Home {
	stopped := full()
	stopped.Stack, stopped.AtBoot = stack(status.Stopped), true
	onMachine := full()
	onMachine.Stack, onMachine.Blocked, onMachine.Access, onMachine.OnMachine = nil, nil, access.Access{}, true
	return []Home{
		{Name: "outside", Home: menu.Home{Name: homes.Default, Dir: Dir, Now: fixture.Now, Secrets: secrets(), VMNeeds: vmNeeds, ProcessNeeds: processNeeds, Boots: true}},
		{Name: "running", Home: full()},
		{Name: "stopped", Home: stopped},
		{Name: "empty", Home: menu.Home{Name: homes.Default, Dir: Dir, Exists: true, Now: fixture.Now, Stack: stack(status.Stopped), Lookup: Lookup{}}},
		{Name: "vm-unfinished", Home: inVM(vmstate.Unfinished)},
		{Name: "vm-stopped", Home: inVM(vmstate.Stopped)},
		{Name: "vm-running", Home: inVM(vmstate.Running)},
		{Name: BrowserHome, Home: onMachine},
		{Name: "on-machine-outside", Home: menu.Home{Name: homes.Default, Now: fixture.Now, Secrets: secrets(), OnMachine: true, VMNeeds: awayVMNeeds, ProcessNeeds: awayProcessNeeds}},
	}
}

// errAway stands for what a step hands back where its need is missing.
var errAway = errors.New("left to a machine")

// What a new home needs from a machine that meets every need.
var (
	serviceManager = need.Need{Name: "Service manager", Met: true, Says: "your service manager answers"}
	vmNeeds        = []need.Need{{Name: "/dev/kvm", Met: true, Says: "KVM open to you"}, serviceManager}
	processNeeds   = []need.Need{
		{Name: "Docker Engine", Software: true, Met: true, Says: "29.9.3"},
		{Name: "Compose", Software: true, Met: true, Says: "5.8.1"},
		{Name: "Confinement", Met: true, Says: "runc with AppArmor"},
		serviceManager,
	}
)

// What a new home needs where the menu runs in the browser, which leaves the VM and the stack to a machine.
var (
	awayVMNeeds = []need.Need{
		{Name: "Hypervisor", Says: "needs a hypervisor: install o3s on a machine", Err: errAway},
		{Name: "Service manager", Says: "needs the user's service manager: install o3s on Linux, macOS or Windows", Err: errAway},
	}
	awayProcessNeeds = []need.Need{
		{Name: "Docker Engine", Software: true, Says: "needs Docker Engine: install o3s on a machine with Docker", Err: errAway},
		{Name: "Compose", Software: true, Says: "needs Compose: install o3s on a machine with Docker", Err: errAway},
		{Name: "Confinement", Says: "needs AppArmor or Sysbox: install o3s on a machine with Docker", Err: errAway},
		{Name: "Service manager", Says: "needs the user's service manager: install o3s on a machine with Docker", Err: errAway},
	}
)

// full is a home on this machine that holds a bit of everything: hosts open for good, for a while and past their
// end, secrets set and waiting, a sign-in signed in and one passing through, keys an agent holds with a window open
// and one no agent holds, a store, both its features installed, the tool with an option set, a project, a job, and a
// machine that starts homes at boot.
func full() menu.Home {
	return menu.Home{
		Name:   homes.Default,
		Dir:    Dir,
		Exists: true,
		Now:    fixture.Now,
		Hosts: []config.Host{
			{Name: fixture.Host, Ports: []int{fixture.OtherPort, fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
			{Name: fixture.Subdomain, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}}}, Expires: fixture.InAnHourText, NeededBy: config.NeededBy{Run: []string{"user"}}},
			{Name: fixture.ThirdHost, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.VerifiedSignIn, Inject: []string{"header"}}}, Expires: fixture.LongAgoText, NeededBy: config.NeededBy{Run: []string{"user"}}},
			{Name: fixture.OtherHost, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.SignIn, Inject: []string{"header"}}}, NeededBy: config.NeededBy{Run: []string{Tool}}},
		},
		Blocked:   []blocked.Name{{Name: fixture.RefusedName, Attempts: 3, LastSeen: fixture.Now.Add(-2 * time.Hour)}},
		Secrets:   secrets(),
		Keys:      keys(),
		SignIns:   signIns(),
		Stores:    []string{fixture.Store},
		Installed: []menu.Installed{{Package: Tool, Tag: fixture.Major, Options: map[string]string{fixture.Choice: fixture.OtherChoiceValue}}, {Package: Other, Tag: fixture.Major, Options: map[string]string{}}},
		Stack:     stack(status.Running),
		Size:      strconv.Itoa(fixture.VMSetCPUs) + " CPUs · " + fixture.VMSetMemory,
		Projects:  []string{fixture.HostedRepo},
		Jobs:      []config.Job{job()},
		Lookup:    Lookup{Installed: []string{Tool, Other}},
		Boots:     true,
		Approvals: approvals(),
		Access:    liveAccess(),
	}
}

// liveAccess is what the full home's host process lets the cage do: hosts it reaches in the run and the build, a
// secret with scopes beyond the features, a sign-in, what this machine hands the cage and a feature that lifts its
// limits.
func liveAccess() access.Access {
	return access.Access{
		Reach: []access.Reach{
			{Phase: config.Run, Host: fixture.Host, Ports: []int{fixture.Port}},
			{Phase: config.Run, Host: fixture.Subdomain, Ports: []int{fixture.Port}, Secrets: []string{fixture.Secret}, Until: fixture.InAnHourText},
			{Phase: config.Build, Host: fixture.OtherHost, Ports: []int{fixture.Port}},
		},
		Secrets: []access.Secret{
			{Name: fixture.Secret, Kind: access.Classic, Host: fixture.Subdomain, Scopes: []string{"admin:org", "repo", "delete_repo"}, More: []string{"admin:org", "delete_repo"}, Declared: true, Since: fixture.Now},
			{Name: fixture.OtherSecret, Kind: access.FineGrained, Link: fixture.TokenSettings, Expires: fixture.InAnHourText},
		},
		SignIns:     []access.SignIn{{Name: fixture.SignIn, StandIns: true, SignedIn: true, Scopes: []string{"repo"}, ScopesNamed: true}},
		FromMachine: []access.Forward{{What: Dir, Mode: access.ReadOnly, Via: access.Engine}, {What: "SSH agent", Mode: access.Forwarded, Via: "VS Code", Issue: "#160"}},
		Widen:       []access.Widening{{Feature: Other, Privileged: true}},
	}
}

// approvals are a window to a host and a job waiting for the user's answer, and a signing window the user allowed.
func approvals() []approval.Entry {
	policy := json.RawMessage(`{"name":"` + fixture.Job + `","hosts":[{"name":"` + fixture.Host + `","ports":[443]}],"run":["make apply"]}`)
	return []approval.Entry{
		{Window: &approval.Window{Key: fixture.Key, Destination: fixture.SSHHost}, For: time.Hour, ID: fixture.ApprovalID, Asked: fixture.Now, State: status.Pending},
		{Job: &approval.Job{Name: fixture.Job, Step: approval.StepPlan, Project: fixture.GitHost + "/" + fixture.Repo, Policy: policy, Commit: fixture.Commit, PlanHash: fixture.PlanHash}, For: 10 * time.Minute, ID: fixture.OtherApprovalID, Asked: fixture.Now, State: status.Pending},
		{Window: &approval.Window{Key: fixture.Key, Namespace: fixture.Namespace}, For: time.Hour, ID: fixture.ThirdApprovalID, Asked: fixture.Now, Answered: fixture.Now, State: status.Allowed, By: approval.ByUser},
	}
}

// keys are a key no agent holds that signs alone, an age key on this machine with its recipient, and a key an agent
// holds, bound to a host and commit signing with a window open there, in the order o3s.json keeps them, by name.
func keys() []menu.BoundKey {
	return []menu.BoundKey{
		{Name: fixture.OtherKey, Kind: config.KeySSH, Fingerprint: fixture.OtherFingerprint, Namespaces: []string{fixture.Namespace}, Agent: status.Missing},
		{Name: fixture.AgeKey, Kind: config.KeyAge, Agent: status.Unknown, Recipient: fixture.AgeRecipient},
		{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost}, Namespaces: []string{fixture.Namespace}, Agent: status.Ready, Open: []menu.KeyWindow{{Target: fixture.Namespace, Until: fixture.InAnHour}}},
	}
}

// job is a job that plans on main and applies the approved plan, reaching one host with a secret in each phase.
func job() config.Job {
	return config.Job{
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
			{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}, Methods: []string{fixture.Method}, Host: fixture.Subdomain, Phases: []string{config.PlanPhase}},
			{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}, Host: fixture.Subdomain, Phases: []string{config.ApplyPhase}},
		},
		Plain:   []string{fixture.PlainName},
		Hosts:   []config.JobHost{{Name: fixture.Subdomain, Ports: []int{fixture.Port}}},
		Returns: []string{fixture.EncryptedState, config.ReturnLog},
	}
}

// secrets are a secret waiting for its value and one that holds it, which ends within the days o3s warns ahead.
func secrets() []menu.Secret {
	return []menu.Secret{{Name: fixture.Secret}, {Name: fixture.OtherSecret, Set: true, Expires: fixture.InAnHourText}}
}

// OAuth are the sign-ins the full home's settings hold: one with stand-ins, which holds a grant, and one whose tool
// checks its tokens, which the user lets pass through.
func OAuth() []config.OAuth {
	return []config.OAuth{
		{Name: fixture.SignIn, Token: fixture.TokenEndpoint, NeededBy: []string{Tool}},
		{Name: fixture.VerifiedSignIn, Token: fixture.TokenEndpoint, Standins: new(false), Passthrough: true, NeededBy: []string{"user"}},
	}
}

// signIns are the full home's sign-ins as the menu shows them, the one with stand-ins signed in.
func signIns() []menu.SignIn {
	var out []menu.SignIn
	// Show every sign-in the settings hold
	for _, o := range OAuth() {
		out = append(out, menu.SignIn{Name: o.Name, StandIns: o.StandIns(), Passthrough: o.Passthrough, SignedIn: o.StandIns()})
	}
	return out
}

// stack is where every part of the stack stands, all in the same state.
func stack(state status.Word) []menu.Fact {
	return []menu.Fact{{Label: "Cage", State: state}, {Label: "Host", State: state}}
}

// inVM is the full home with its stack in its VM, in the state given, its files kept on this machine.
func inVM(state vmstate.State) menu.Home {
	h := full()
	h.VM, h.Stack = state, []menu.Fact{{Label: "VM", State: state.Word()}}
	return h
}

// Lookup is a store that offers the tool and another feature, the tool with an option of every kind and both waiting
// for a secret, and newer versions of the cli, the stack and the tool where the home installs it.
type Lookup struct {
	// Installed are the features the home installs, the only ones a newer version reaches.
	Installed []string
}

// Catalog lists the features the store offers, and fails for any other store.
func (Lookup) Catalog(store string) ([]menu.Offer, error) {
	// Turn away a store out of reach
	if store != fixture.Store {
		return nil, errors.New("read the features of " + store + ": unreachable")
	}
	return []menu.Offer{{ID: fixture.OtherFeature, Description: fixture.OtherFeatureAbout}, {ID: fixture.Feature, Name: fixture.FeatureTitle, Description: fixture.FeatureAbout}}, nil
}

// Peek lists the features the store offers at once, as a catalog read already.
func (l Lookup) Peek(store string) ([]menu.Offer, bool, error) {
	catalog, err := l.Catalog(store)
	return catalog, true, err
}

// Add shows what a feature brings, the tool with the options it offers.
func (Lookup) Add(id string) (menu.Preview, error) {
	pv := menu.Preview{Hosts: []string{fixture.NewHost + ":" + strconv.Itoa(fixture.Port)}, Waiting: []string{fixture.Secret}}
	// Offer the tool's options alone
	if id == Tool {
		pv.Options = []menu.FeatureOption{
			{Name: fixture.Toggle, Type: "boolean", Default: "false", Description: fixture.ToggleAbout},
			{Name: fixture.Choice, Type: "string", Default: fixture.ChoiceValue, Enum: []string{fixture.ChoiceValue, fixture.OtherChoiceValue}, Description: fixture.ChoiceAbout},
			{Name: fixture.Free, Type: "string", Default: fixture.FloatingTag, Proposals: []string{fixture.FloatingTag, fixture.Proposal}, Description: fixture.FreeAbout},
		}
	}
	return pv, nil
}

// Remove shows what leaves with a feature.
func (Lookup) Remove(string) (menu.Preview, error) {
	return menu.Preview{Hosts: []string{fixture.OtherHost + ":" + strconv.Itoa(fixture.Port)}}, nil
}

// Release names the cli's newer version, as a check already in.
func (Lookup) Release() (menu.Update, bool) {
	return menu.Update{Target: menu.CLI, Name: menu.CLI, Change: fixture.Version + " -> " + fixture.NewerVersion}, true
}

// Updates lists newer versions of the cli, the stack and the tool where the home installs it.
func (l Lookup) Updates() ([]menu.Update, error) {
	out := []menu.Update{
		{Target: menu.CLI, Name: menu.CLI, Change: fixture.Version + " -> " + fixture.NewerVersion},
		{Target: menu.Image, Name: menu.Image, Change: fixture.StackChange},
	}
	// Name the tool's newer version where the home installs it
	if slices.Contains(l.Installed, Tool) {
		out = append(out, menu.Update{Target: Tool, Name: fixture.Feature, Change: fixture.Major + " -> " + fixture.NewerMajor})
	}
	return out, nil
}
