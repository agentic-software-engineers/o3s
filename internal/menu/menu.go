// Package menu leads through the views and dialogs of bare o3s, each ending in the command lines the CLI runs.
package menu

import (
	"slices"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// Home is what the menu knows about the home it runs in when it starts, and where it asks the stores.
type Home struct {
	// Name is the home's name, or the name a new home takes.
	Name string
	// Dir is the user's folder the home stands in, and empty for a home whose VM a driver runs, which the header names
	// as home and its name.
	Dir string
	// Exists marks a folder that holds a home already.
	Exists bool
	// VM is where the VM of a home that lives in one stands, and empty for a home on this machine.
	VM vmstate.State
	// OnMachine marks a home whose files alone live where the menu runs, its VM, its stack and its cage left to a
	// machine home.
	OnMachine bool
	// Now is the moment the menu reads the home at, which end times count from.
	Now   time.Time
	Hosts []config.Host
	// Blocked are the names the cage asked for and the firewall refused, the most recent first.
	Blocked []blocked.Name
	// Keys are the keys the home binds, with what the host process knows of them.
	Keys    []BoundKey
	Secrets []Secret
	// SignIns are the home's sign-ins, which hold no value, as the host keeps their tokens.
	SignIns []SignIn
	Stores  []string
	// Installed are the features the cage installs, in the order it installs them.
	Installed []Installed
	// Stack names whether each part of the stack runs.
	Stack []Fact
	// Size names the processors and memory the cage runs within, and stays empty where they stay unknown.
	Size string
	// Access is what the home's host process lets the cage do at the moment of the read, and empty while it stays out
	// of reach.
	Access access.Access
	// AccessErr is why the read of the access failed, and nil where it succeeded or the home has no host process to ask.
	AccessErr error
	// Projects are the projects the workspace lists, as host/owner/name.
	Projects []string
	// Jobs are the policies of the jobs the cage may ask the host to run.
	Jobs []config.Job
	// Homes are the names of the homes this machine keeps, which a new home's name stays apart from.
	Homes []string
	// Pick marks a machine whose several homes leave the user to pick the one the menu works on.
	Pick bool
	// VMNeeds and ProcessNeeds are what a new home needs from this machine to run in its VM or on this machine's
	// kernel.
	VMNeeds, ProcessNeeds []need.Need
	// Boots marks a machine that starts a home at boot, before anyone logs in.
	Boots bool
	// IDE marks a machine where VS Code reaches the cage of a home in its VM from the terminal o3s runs in.
	IDE bool
	// AtBoot marks a home the machine starts at boot, its start left to the user otherwise.
	AtBoot bool
	// Approvals are what waits in the home's approval queue for the user's answer, and the latest answers.
	Approvals []approval.Entry
	Lookup    Lookup
}

// Installed is a feature the cage installs, with the tag it follows and the options it sets.
type Installed struct {
	Package, Tag string
	Options      map[string]string
}

// Lookup asks the stores what they offer and works out what a change brings to the home.
type Lookup interface {
	// Catalog lists the features a store offers, once its catalog is read.
	Catalog(store string) ([]Offer, error)
	// Peek lists the features a store offers where its catalog is read already, and reports whether it is.
	Peek(store string) ([]Offer, bool, error)
	// Add shows what adding a feature brings.
	Add(id string) (Preview, error)
	// Remove shows what leaves with a feature.
	Remove(pkg string) (Preview, error)
	// Updates lists every part with a newer version: the cli, the stack and each feature.
	Updates() ([]Update, error)
	// Release names the cli's newer version where the check for it is in already, an empty update for a cli that is
	// current, and reports whether the check is in.
	Release() (Update, bool)
}

// Offer is a feature a store offers, with how it names it and what it does.
type Offer struct {
	ID, Name, Description string
}

// Update is a part with a newer version: the name update takes it by, how the screen names it, and what changes.
type Update struct {
	Target, Name, Change string
}

// Preview is what a change brings or takes away before it applies: the hosts with their ports, the env values, and
// the secrets it waits for.
type Preview struct {
	Hosts, Env []string
	Waiting    []string
	// Options are the settings the feature offers for the user to set.
	Options []FeatureOption
}

// FeatureOption is a setting a feature offers, with the values it takes and the one it falls back to.
type FeatureOption struct {
	Name, Type, Default string
	Enum, Proposals     []string
	Description         string
}

// Secret is a secret the home knows, whether it holds a value, and when it ends, empty where the home names no end.
type Secret struct {
	Name    string
	Set     bool
	Expires string
}

// Kind is the way a question takes its answer.
type Kind int

const (
	// Select takes one of the options.
	Select Kind = iota
	// Multi takes any number of the options.
	Multi
	// Input takes a line of text.
	Input
	// Hidden takes a line of text the screen keeps hidden.
	Hidden
	// Confirm takes an agreement or a refusal.
	Confirm
	// View shows a group's tabs and takes the tab with the row or the key the user picks in it.
	View
	// Checklist takes one of the options whose needs the machine meets, each option unfolding its needs where the
	// cursor rests on it.
	Checklist
	// Review shows the values a change takes, each on its own row the user edits in place, and takes the change by
	// its action.
	Review
)

// Question is one step of a dialog.
type Question struct {
	Key   string
	Kind  Kind
	Title string
	// Role names in a short noun the part the screen plays, the same in every home.
	Role string
	// About says in one line what the question is about.
	About   string
	Options []Option
	Default []string
	Preview []string
	// Summary sums up the preview in one line, which stays in view beside the question.
	Summary string
	// Facts are the labeled facts a detail shows above its actions.
	Facts []Fact
	// Example shows the form a line of text takes.
	Example string
	// Completes names the earlier question whose answer this one finishes, as a typed value finishes the choice to
	// type one.
	Completes string
	// Suggestions are values a line of text completes to from what the user typed.
	Suggestions []string
	// Check reads a line of text as the user types it, in plain words where it holds, and names the rule it breaks
	// otherwise.
	Check func(string) (string, error)
	// Names marks a question whose answer names what the dialog goes on with, which the trail then carries.
	Names bool
	// Numbered numbers the options, so a digit picks one.
	Numbered bool
	// Tabs are the tabs a view shows. A view's default names the tab it opens at and the row it starts on.
	Tabs []Tab
	// Rows are the values a review shows, and Action what it does once the user takes it.
	Rows   []Row
	Action Action
}

// Row is one value a review shows: its label, the value, and the state it is in.
type Row struct {
	Label, Value string
	// State is the state the value is in, such as a secret that holds its value, and empty for none.
	State status.Word
	// Edit names the question whose answer the row shows, which the review asks again from that answer, and stays
	// empty for a value the flow fixes.
	Edit string
	// Question is the question a row asks where the dialog went past it, the row's value its default.
	Question *Question
}

// Action is what a review does once the user takes it: the verb that names it, which its key starts with, and a line
// that says what it does. A review answers yes once the user takes it, followed by the name typed back where it asks
// for one.
type Action struct {
	Verb, Note string
	// Typed is the name a removal that loses data asks the user to type back, which the action waits for.
	Typed string
}

// Pending reports whether a view waits for rows still on their way, so its screen asks again for them.
func (q Question) Pending() bool {
	return slices.ContainsFunc(q.Tabs, func(t Tab) bool { return t.Loading })
}

// Fact is one labeled fact a detail shows: a value, the state it is in, or both.
type Fact struct {
	Label, Value string
	State        status.Word
}

// Cell is the fact's value and state as one cell.
func (f Fact) Cell() Cell {
	return Cell{Value: f.Value, State: f.State}
}

// Cell is one value of a row, the state it is in, or both, the state after the value.
type Cell struct {
	Value string
	State status.Word
}

// Plain is how a cell reads without a screen, as a piped table writes it: the value, then the state's word.
func (c Cell) Plain() string {
	return strings.TrimSpace(c.Value + " " + string(c.State))
}

// Plain is how a row of cells reads without a screen, each cell by its plain words.
func Plain(cells []Cell) []string {
	out := make([]string, len(cells))
	// Write every cell in its plain words
	for i, c := range cells {
		out[i] = c.Plain()
	}
	return out
}

// Tab is one tab of a view: what it holds, what it says while it is empty, how its rows answer, and the labels of its
// columns.
type Tab struct {
	Name, About, Empty string
	Options            []Option
	// Header labels the rows' label and each of their columns, the words the piped tables use.
	Header []string
	// Multi marks a tab whose rows the user marks and hands back together, the ones in Marked marked from the start.
	Multi  bool
	Marked []string
	// Reorder lets the user pick a row up, move it and drop it, which answers Order, the row and every row's value in
	// the new order.
	Reorder bool
	// Loading marks a tab whose rows are still on their way, which the view asks for again until they all came in.
	Loading bool
	// Keys are the single keys the tab acts on beside Enter.
	Keys []Key
	// Facts are the labeled facts the tab shows above its rows.
	Facts []Fact
	// Groups are the groups the tab holds below its own rows, in order, each row of one naming it.
	Groups []Group
}

// Group is a set of rows a tab holds below its own under a label, with the labels of its own columns.
type Group struct {
	Name string
	// Header labels the group's rows' label and each of their columns.
	Header []string
}

// Own are the tab's own rows, the rows of its groups left out.
func (t Tab) Own() []Option {
	var out []Option
	// Take every row of the tab's own
	for _, o := range t.Options {
		// Take a row outside every group
		if o.Group == "" {
			out = append(out, o)
		}
	}
	return out
}

// Key is a single key a tab acts on, the help it shows, and the value it answers with.
type Key struct {
	Key, Help, Value string
	// Route names the group and the group's tab the key leads to, where it leads out of the view.
	Route Route
}

// Route names a group and a tab of its view, the group's own question where the tab is empty.
type Route struct {
	Group, Tab string
}

// Option is one choice of a question, shown by its label with its columns lined up and a line that says what it is.
type Option struct {
	Value string
	// Label is how the option shows, its value where the label is empty.
	Label string
	// Columns line up beside the label across the rows of a list.
	Columns []Cell
	// Detail says in a line directly under the highlighted option what it is.
	Detail string
	// Badge marks the option beside its label, lit.
	Badge string
	// Tag names the option's state beside its label in a dim word.
	Tag string
	// Needs are what the machine needs for the option, each met or missing, which a checklist unfolds below it.
	Needs []need.Need
	// Group names the group of its tab the option shows in, and stays empty for a row of the tab's own.
	Group string
	// Opens is the place of the view a pick moves to in place of answering, and empty for a row that answers.
	Opens Place
}

// Place is a tab of a view and the row on it the cursor rests on.
type Place struct {
	Tab, Row string
}

// Shown is how an option shows, its label or else its value.
func (o Option) Shown() string {
	// Take the label where the option has one
	if o.Label != "" {
		return o.Label
	}
	return o.Value
}

// Answer is what the user gave one question.
type Answer struct {
	Key    string   `json:"key"`
	Values []string `json:"values"`
}

// Answers are the answers given so far, in the order the dialog asked.
type Answers []Answer

// With hands back the answers with one more.
func (a Answers) With(key string, values []string) Answers {
	return append(slices.Clone(a), Answer{Key: key, Values: values})
}

// has reports whether a question was answered.
func (a Answers) has(key string) bool {
	return slices.ContainsFunc(a, func(x Answer) bool { return x.Key == key })
}

// get hands back the first value given a question.
func (a Answers) get(key string) string {
	values := a.all(key)
	// Read a question lacking a value as empty
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// all hands back every value given a question.
func (a Answers) all(key string) []string {
	i := slices.IndexFunc(a, func(x Answer) bool { return x.Key == key })
	// Read an unanswered question as empty
	if i < 0 {
		return nil
	}
	return a[i].Values
}

// Command is the command line a dialog ends in, the value it hands on stdin, and a note where it stays idle.
type Command struct {
	Args  []string
	Stdin *string
	Note  string
	// Terminal marks a command that needs the real terminal: to ask for sudo or to hand it to a shell.
	Terminal bool
	// Quiet marks a command whose success shows as the view it changed, its output hidden.
	Quiet bool
	// Restart marks a command that replaces the binary the menu runs, which opens the menu again at the group's view
	// once the command succeeds.
	Restart bool
	// Home names the home the menu works on from now on, which the menu switches to in place of running a command.
	Home string
	// Progress shows a command that names its steps as its steps ticking off, in place of its output.
	Progress *Progress
}

// Values a dialog answers with beside the rows it shows.
const (
	none  = "none"
	fresh = "+new"
	typed = "+type"
	yes   = "yes"
	add   = "+add"
	back  = "+back"
	// always keeps a host open for good.
	always = "always"
)

// Next hands back the question a dialog asks next, or reports that it is done asking.
func Next(h Home, a Answers) (Question, bool) {
	return next(h, a)
}

// Plan builds the command lines the answers lead to, in the order they run.
func Plan(h Home, a Answers) []Command {
	return plan(h, a)
}

// Open is the answers that open the menu at a group's view, the stores opening at the feature view's Stores tab, and
// the secrets and the keys at the credential view's tab of theirs.
func Open(path ...string) Answers {
	var a Answers
	// Open at the group the path names, the secrets and the keys at their tab of the credentials
	switch {
	case len(path) > 0 && path[0] == "secret":
		return a.With("do", []string{credential}).With("tab", []string{secretsTab})
	case len(path) > 0 && path[0] == "key":
		return a.With("do", []string{credential}).With("tab", []string{keysTab})
	case len(path) > 0:
		a = a.With("do", []string{path[0]})
	}
	// Open at the feature view's Stores tab for the stores
	if len(path) > 1 && path[0] == "feature" && path[1] == "store" {
		a = a.With("tab", []string{storesTab})
	}
	return a
}

// works reports whether a group works where the menu runs: init outside a home, the approvals and the cage beside any
// home whose machine runs it here, the credentials on this machine always, and every other group inside a home.
func works(h Home, group string) bool {
	inVM := h.VM != ""
	// Judge each group by where it acts
	switch group {
	case "init":
		return !h.Exists && !inVM
	case "approval", "cage":
		return (h.Exists || inVM) && !h.OnMachine
	case credential:
		return true
	}
	return h.Exists
}

// stackState is whether the cage runs, or the VM of a home that lives in one.
func stackState(h Home) status.Word {
	// Read the cage's own part of the stack, or the VM
	for _, f := range h.Stack {
		// Take the state of the cage or the VM
		if f.Label == "Cage" || f.Label == "VM" {
			return f.State
		}
	}
	return status.Stopped
}

// next hands back the question a dialog asks next, or reports that it is done asking.
func next(h Home, a Answers) (Question, bool) {
	// Ask which home the menu works on, where the machine keeps several and the dialog has not started elsewhere
	if h.Pick && !a.has("do") {
		return ask(a, Question{Key: "home", Kind: Select, Title: "Which home?", Role: "Home", About: "This machine keeps several homes.", Options: homeOptions(h.Homes)})
	}
	// Show the home first
	if !a.has("do") {
		return homeView(h), false
	}
	a = route(a)
	// Follow the dialog of the group
	switch a.get("do") {
	case "init":
		return initQuestion(h, a)
	case "approval":
		return approvalDialog(h, a)
	case "cage":
		return cageDialog(h, a)
	case "feature":
		return featureDialog(h, a)
	case "firewall":
		return firewallDialog(h, a)
	case credential:
		return credentialDialog(h, a)
	case "job":
		return jobDialog(h, a)
	case "project":
		return projectDialog(h, a)
	case "update":
		return updateDialog(h, a)
	}
	return Question{}, true
}

// homeOptions offers each home by its name.
func homeOptions(names []string) []Option {
	options := make([]Option, len(names))
	// Offer every home
	for i, n := range names {
		options[i] = Option{Value: n}
	}
	return options
}

// plan builds the command lines the answers lead to, in the order they run.
func plan(h Home, a Answers) []Command {
	// Switch to the home the user picked
	if a.has("home") {
		return []Command{{Home: a.get("home")}}
	}
	a = route(a)
	// Build the commands of the group's dialog
	switch a.get("do") {
	case "init":
		return initPlan(h, a)
	case "approval":
		return approvalPlan(a)
	case "cage":
		return cagePlan(h, a)
	case "feature":
		return featurePlan(h, a)
	case "firewall":
		return firewallPlan(h, a)
	case credential:
		return credentialPlan(h, a)
	case "job":
		return jobPlan(a)
	case "project":
		return projectPlan(h, a)
	case "update":
		return updatePlan(h, a)
	}
	return nil
}

// view hands back what the user picked in a group's view: the tab and the values the row or the key answered with.
func view(a Answers) (string, []string) {
	return pickedIn(a, "view")
}

// pickedIn hands back what the user picked in the view a key names: the tab and the values the row or the key
// answered with.
func pickedIn(a Answers, key string) (string, []string) {
	v := a.all(key)
	// Read a view awaiting an answer as empty
	if len(v) == 0 {
		return "", nil
	}
	return v[0], v[1:]
}

// ReviewKey names the review's answer, which the review gives once the user takes its action.
const ReviewKey = "review"

// confirmed reports whether the user took the review's action.
func confirmed(a Answers) bool {
	return a.get(ReviewKey) == yes
}

// removal reviews what a removal takes away on rows that show it as it stands. Where the removal loses data, lost is
// the name of what goes, which the user types back before the action takes it, and it stays empty where the removal
// loses nothing.
func removal(title, about string, rows []Row, note, lost string) Question {
	return review(title, about, rows, Action{Verb: "Remove", Note: note, Typed: lost})
}

// removes reports whether the user took a removal: its action, and where the removal loses data, lost, the name of
// what goes, typed back. Every removal's plan asks it, with the same lost its review names.
func removes(a Answers, lost string) bool {
	v := a.all(ReviewKey)
	// Take a removal that loses nothing on its action alone
	if lost == "" {
		return confirmed(a)
	}
	return confirmed(a) && len(v) > 1 && strings.TrimSpace(v[1]) == lost
}

// review shows the values a change takes on their rows below the question it asks and the sentence that says what
// happens, then the action that takes the change.
func review(title, about string, rows []Row, action Action) Question {
	return Question{Key: ReviewKey, Kind: Review, Title: title, Role: "Review", About: about, Rows: rows, Action: action}
}

// detail asks what to do with one row of a view, showing its facts above its actions.
func detail(facts []Fact, actions ...Option) Question {
	return Question{Key: "action", Kind: Select, Title: "What do you want to do?", Role: "Entry", Facts: facts, Options: append(actions, Option{Value: back, Label: "Back"})}
}

// ask hands back a question until it is answered, and then ends the dialog.
func ask(a Answers, q Question) (Question, bool) {
	// End the dialog once the question is answered
	if a.has(q.Key) {
		return Question{}, true
	}
	return q, false
}

// Order is what a view answers after the tab's value where the user dropped a row in a new place, followed by the row
// and every row's value in the new order.
const Order = "+order"
