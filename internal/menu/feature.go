package menu

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// The tabs of the feature view.
const (
	installedTab = "Installed"
	discoverTab  = "Discover"
	storesTab    = "Stores"
)

// Values the feature view and a feature's detail answer with.
const (
	configure = "configure"
)

// featureView shows the installed features in the order they install, every feature the stores offer, and the
// stores.
func featureView(h Home, a Answers) Question {
	installed := Tab{Name: installedTab, About: "Installed in this order on every rebuild. Pick one up with m to reorder it.", Empty: "No features yet. Mark the ones you want on the Discover tab.", Header: InstalledHeader, Reorder: true}
	// Show every installed feature as its row
	for _, f := range h.Installed {
		installed.Options = append(installed.Options, Option{Value: f.Package, Label: path.Base(f.Package), Columns: InstalledRow(f, h.Hosts)})
	}
	rows, loading := offers(h)
	discover := Tab{Name: discoverTab, About: "Every feature the stores offer. Mark the ones the cage installs.", Empty: "No store offers a feature. Add one on the Stores tab.", Header: []string{"FEATURE", "STORE", "STATE"}, Multi: true, Options: rows, Marked: packages(h), Loading: loading}
	// Say that the features are on their way while the stores answer
	if loading && len(rows) == 0 {
		discover.Empty = "Loading the stores' features…"
	}
	stores := Tab{Name: storesTab, About: "Where features come from.", Options: []Option{{Value: add, Label: "+ Add a store…"}}}
	// Show every store
	for _, s := range h.Stores {
		stores.Options = append(stores.Options, Option{Value: s})
	}
	return Question{Key: "view", Kind: View, Title: "What do you want to change?", Role: "Feature", Tabs: []Tab{installed, discover, stores}, Default: []string{a.get("tab")}}
}

// offers lists every feature the stores offer, the installed ones among them, by store/id, and reports whether a store's
// catalog is still on its way. Peek takes what is read already, so the view shows it at once.
func offers(h Home) ([]Option, bool) {
	var out []Option
	loading := false
	// Take every store's catalog that is read
	for _, s := range h.Stores {
		catalog, read, err := h.Lookup.Peek(s)
		// Wait for a catalog on its way, and leave out a store out of reach
		if !read || err != nil {
			loading = loading || !read
			continue
		}
		out = append(out, offerRows(h, s, catalog)...)
	}
	return out, loading
}

// offerRows shows a store's features by their id, with what they do and the store, each installed one marked in a
// column.
func offerRows(h Home, store string, catalog []Offer) []Option {
	out := make([]Option, 0, len(catalog))
	// Show every feature of the store
	for _, f := range catalog {
		o := Option{Value: store + "/" + f.ID, Label: f.ID, Detail: words.Or(f.Description, f.Name), Columns: []Cell{{Value: path.Base(path.Dir(store))}}}
		// Mark a feature the cage installs already in a column of its own
		if slices.Contains(packages(h), o.Value) {
			o.Columns = append(o.Columns, Cell{State: status.Installed})
		}
		out = append(out, o)
	}
	return out
}

// offered lists every feature the stores offer, waiting for every catalog, as the changes a dialog plans need.
func offered(h Home) []Option {
	var out []Option
	// Take every store's catalog once it is read
	for _, s := range h.Stores {
		catalog, err := h.Lookup.Catalog(s)
		// Leave out a store out of reach
		if err != nil {
			continue
		}
		out = append(out, offerRows(h, s, catalog)...)
	}
	return out
}

// packages lists the packages of the installed features.
func packages(h Home) []string {
	out := make([]string, len(h.Installed))
	// Take every installed feature's package
	for i, f := range h.Installed {
		out[i] = f.Package
	}
	return out
}

// featureDialog asks what adding, configuring, ordering or removing features and stores needs, starting at the
// feature view.
func featureDialog(h Home, a Answers) (Question, bool) {
	// Show the view first
	if !a.has("view") {
		return featureView(h, a), false
	}
	tab, picked := view(a)
	// Follow what the user picked on its tab
	switch tab {
	case installedTab:
		// End a new order or an empty pick, which the plan runs or leaves
		if len(picked) == 0 || picked[0] == Order {
			return Question{}, true
		}
		return installedDialog(h, a, picked[0])
	case discoverTab:
		return discoverDialog(h, a, picked)
	case storesTab:
		return storeDialog(h, a, picked)
	}
	return Question{}, true
}

// installedDialog asks what to do with an installed feature, then what configuring or removing it needs.
func installedDialog(h Home, a Answers, pkg string) (Question, bool) {
	pv, err := h.Lookup.Add(pkg)
	// Show the feature's facts and what the user can do with it
	if !a.has("action") {
		var actions []Option
		// Offer to configure a feature that offers options
		if err == nil && len(pv.Options) > 0 {
			actions = append(actions, Option{Value: configure, Label: "Configure options"})
		}
		actions = append(actions, Option{Value: remove, Label: "Remove"})
		return detail(featureFacts(h, pkg), actions...), false
	}
	// Follow what the user chose
	switch a.get("action") {
	case configure:
		// Show every option first, each with the value it holds
		if !a.has(optionsKey) {
			return optionsView(h, pkg, pv.Options), false
		}
		o, ok := pickedOption(a, pv.Options)
		// End where the pick misses every option
		if !ok {
			return Question{}, true
		}
		// Ask the option's value first, starting from the value it holds
		if !a.has(optionKey(o)) {
			return optionQuestion(o, current(h, pkg, o)), false
		}
		rows := []Row{{Label: "Feature", Value: path.Base(pkg)}, {Label: o.Name, Value: a.get(optionKey(o)), Edit: optionKey(o)}}
		return ask(a, review("Set "+o.Name+" of "+path.Base(pkg)+"?", "The cage takes the value on its next rebuild.", rows, Action{Verb: "Apply", Note: "sets the option"}))
	case remove:
		rm, err := h.Lookup.Remove(pkg)
		// End the dialog where the change stays unknown
		if err != nil {
			return Question{}, true
		}
		rows := append([]Row{{Label: "Feature", Value: path.Base(pkg)}}, leaveRows(rm)...)
		return ask(a, removal("Remove "+path.Base(pkg)+"?", "The cage goes without the feature from its next rebuild.", rows, "takes the feature out of the cage", ""))
	}
	return Question{}, true
}

// discoverDialog works out what marking features adds and removes, asks the values of the secrets the new ones wait
// for, then the review.
func discoverDialog(h Home, a Answers, marked []string) (Question, bool) {
	added, removed := changes(h, marked)
	// End where the marks leave the features as they are
	if len(added) == 0 && len(removed) == 0 {
		return Question{}, true
	}
	pv, err := previewAll(h, added)
	// End the dialog where the change stays unknown
	if err != nil {
		return Question{}, true
	}
	// Ask the value of every secret the new features wait for, before the review
	for _, name := range pv.Waiting {
		// Ask for a value the answers still lack
		if !a.has(valueKey(name)) {
			return valueQuestion(name), false
		}
	}
	return ask(a, marksReview(h, added, removed, pv, a))
}

// marksReview shows the features the marks add and remove, what the new ones bring and what leaves with the others,
// and the value of every secret the new ones wait for on a row the user edits.
func marksReview(h Home, added, removed []string, pv Preview, a Answers) Question {
	var rows []Row
	// Name the features the marks add, and the ones they remove
	for _, part := range []struct {
		label string
		pkgs  []string
	}{{"Adds", added}, {"Removes", removed}} {
		// Name a part that changes something
		if len(part.pkgs) > 0 {
			rows = append(rows, Row{Label: part.label, Value: strings.Join(bases(part.pkgs), ", ")})
		}
	}
	rows = append(rows, bringRows(pv)...)
	// Show what leaves with every unmarked feature
	for _, pkg := range removed {
		// Show what leaves where the change is known
		if rm, err := h.Lookup.Remove(pkg); err == nil {
			rows = append(rows, leaveRows(rm)...)
		}
	}
	// Show the value of every secret the new features wait for
	for _, name := range pv.Waiting {
		rows = append(rows, Row{Label: "Secret", Value: name, State: valueState(a.get(valueKey(name)) != ""), Edit: valueKey(name)})
	}
	title, action := "Add "+words.JoinAnd(bases(added))+"?", Action{Verb: "Add", Note: "installs the features on the next rebuild"}
	// Name a change that removes features, and one that adds and removes them
	switch {
	case len(added) == 0:
		title, action = "Remove "+words.JoinAnd(bases(removed))+"?", Action{Verb: "Remove", Note: "takes the features out of the cage"}
	case len(removed) > 0:
		title, action = "Change the features?", Action{Verb: "Apply", Note: "installs and removes the features"}
	}
	return review(title, "The cage takes the change on its next rebuild.", rows, action)
}

// bringRows show the hosts a new feature opens and the env values it sets, each on its own row.
func bringRows(pv Preview) []Row {
	return changeRows(pv, "Opens", "Sets")
}

// leaveRows show the hosts that close and the env values that go with a feature, each on its own row.
func leaveRows(pv Preview) []Row {
	return changeRows(pv, "Closes", "Unsets")
}

// changeRows show the hosts and the env values of a feature's change, each on its own row under the label of its kind.
func changeRows(pv Preview, hosts, env string) []Row {
	var rows []Row
	// Show every host
	for _, host := range pv.Hosts {
		rows = append(rows, Row{Label: hosts, Value: host})
	}
	// Show every env value
	for _, e := range pv.Env {
		rows = append(rows, Row{Label: env, Value: e})
	}
	return rows
}

// bases names features by the last part of their packages.
func bases(pkgs []string) []string {
	out := make([]string, len(pkgs))
	// Take every package's last part
	for i, p := range pkgs {
		out[i] = path.Base(p)
	}
	return out
}

// storeDialog asks the store to add, or what to do with a store, then the review of its addition or its removal.
func storeDialog(h Home, a Answers, picked []string) (Question, bool) {
	// End an empty pick
	if len(picked) == 0 {
		return Question{}, true
	}
	// Ask the store to add, then review it
	if picked[0] == add {
		// Ask the store first
		if !a.has("store") {
			return Question{Key: "store", Kind: Input, Title: "Which store?", Role: "New store", About: "A registry path that holds dev container features.", Example: "ghcr.io/devcontainers/features", Check: checkStore}, false
		}
		store := strings.TrimSpace(a.get("store"))
		return ask(a, review("Add "+store+"?", "The Discover tab offers the store's features.", []Row{{Label: "Store", Value: store, Edit: "store"}}, Action{Verb: "Add", Note: "adds the store"}))
	}
	// Ask what to do with the store
	if !a.has("action") {
		return detail(storeFacts(h, picked[0]), Option{Value: remove, Label: "Remove"}), false
	}
	// Review the removal, the features installed from the store staying
	if a.get("action") == remove {
		rows := append([]Row{{Label: "Store", Value: picked[0]}}, storeRows(h, picked[0])...)
		return ask(a, removal("Remove "+picked[0]+"?", "The features installed from the store stay.", rows, "takes the store off the home", ""))
	}
	return Question{}, true
}

// storeRows show a store's facts as the rows of its review.
func storeRows(h Home, store string) []Row {
	var rows []Row
	// Take every fact as a row
	for _, f := range storeFacts(h, store) {
		rows = append(rows, Row{Label: f.Label, Value: f.Value})
	}
	return rows
}

// featurePlan builds the commands the feature view's dialogs lead to.
func featurePlan(h Home, a Answers) []Command {
	tab, picked := view(a)
	// Go back to the view where the pick is empty or the user stepped back, an empty Discover tab taking every mark off
	if len(picked) == 0 && tab != discoverTab || a.get("action") == back {
		return nil
	}
	// Order the features at once, since moving them back undoes it
	if tab == installedTab && picked[0] == Order && len(picked) > 1 {
		return orderPlan(h, picked[2:])
	}
	added, removed := changes(h, picked)
	// Stay idle where the marks leave the features as they are
	if tab == discoverTab && len(added) == 0 && len(removed) == 0 {
		return nil
	}
	taken := confirmed(a)
	// Take a removal, which loses nothing the cage keeps, on the check every removal shares
	if a.get("action") == remove || tab == discoverTab && len(added) == 0 {
		taken = removes(a, "")
	}
	// Leave everything as it was where the user steps back
	if !taken {
		return nil
	}
	// Add the store the user typed
	if tab == storesTab && picked[0] == add {
		return []Command{{Args: []string{"feature", "store", "add", strings.TrimSpace(a.get("store"))}}}
	}
	// Set the option the user edited
	if tab == installedTab && a.get("action") == configure {
		return configurePlan(h, a, picked[0])
	}
	// Build the commands of the tab
	switch tab {
	case installedTab:
		return installedPlan(picked[0])
	case discoverTab:
		return discoverPlan(h, a, picked)
	}
	return []Command{{Args: []string{"feature", "store", "rm", picked[0], "--yes"}}}
}

// installedPlan builds the removal of an installed feature.
func installedPlan(pkg string) []Command {
	return []Command{{Args: []string{"feature", "rm", pkg, "--no-preview", "--yes"}}}
}

// configurePlan sets the option the user edited quietly, and stays idle where its value stays.
func configurePlan(h Home, a Answers, pkg string) []Command {
	pv, err := h.Lookup.Add(pkg)
	// Name a change that stays unknown
	if err != nil {
		return []Command{{Note: "error: " + err.Error()}}
	}
	o, ok := pickedOption(a, pv.Options)
	v := a.get(optionKey(o))
	// Stay idle where the pick misses every option or keeps its value
	if !ok || !a.has(optionKey(o)) || v == current(h, pkg, o) {
		return nil
	}
	return []Command{{Args: []string{"feature", "configure", pkg, "--option", o.Name + "=" + v}, Quiet: true}}
}

// discoverPlan stores the values the user gave, then adds the marked features and removes the unmarked ones.
func discoverPlan(h Home, a Answers, marked []string) []Command {
	added, removed := changes(h, marked)
	pv, err := previewAll(h, added)
	// Name a change that stays unknown
	if err != nil {
		return []Command{{Note: "error: " + err.Error()}}
	}
	var cmds []Command
	// Store every value the user gave, so the feature finds it in place
	for _, name := range pv.Waiting {
		cmds = append(cmds, storeValue(a, name)...)
	}
	// Add the newly marked features
	if len(added) > 0 {
		cmds = append(cmds, Command{Args: append(append([]string{"feature", "add"}, added...), "--no-preview")})
	}
	// Remove the unmarked ones
	if len(removed) > 0 {
		cmds = append(cmds, Command{Args: append(append([]string{"feature", "rm"}, removed...), "--no-preview", "--yes")})
	}
	return cmds
}

// orderPlan installs the features in the order the user dropped them in, at once and quietly, and stays idle where
// the order stays as it was.
func orderPlan(h Home, order []string) []Command {
	// Stay idle for an order that stays
	if slices.Equal(order, packages(h)) {
		return nil
	}
	return []Command{{Args: append([]string{"feature", "order"}, order...), Quiet: true}}
}

// changes works out which marked features are new and which installed ones the stores offer and the user unmarked.
func changes(h Home, marked []string) ([]string, []string) {
	all := offered(h)
	var added, removed []string
	// Take every marked feature the cage lacks
	for _, id := range marked {
		// Take a feature the cage still lacks
		if !slices.Contains(packages(h), id) {
			added = append(added, id)
		}
	}
	// Take every installed feature the stores offer that the user unmarked
	for _, pkg := range packages(h) {
		// Take an unmarked feature the view showed
		if !slices.Contains(marked, pkg) && slices.ContainsFunc(all, func(o Option) bool { return o.Value == pkg }) {
			removed = append(removed, pkg)
		}
	}
	return added, removed
}

// featureFacts are the facts a feature's detail shows: its tag, its store and the options it sets.
func featureFacts(h Home, pkg string) []Fact {
	i := slices.IndexFunc(h.Installed, func(f Installed) bool { return f.Package == pkg })
	// Show an empty list for a feature the home lacks
	if i < 0 {
		return nil
	}
	f := h.Installed[i]
	facts := []Fact{{Label: "Tag", Value: f.Tag}, {Label: "Store", Value: path.Dir(pkg)}}
	var hosts []string
	// Name every host the feature needs
	for _, host := range h.Hosts {
		// Take a host that names the feature among its reasons
		if name, ok := needsFor(host, pkg); ok {
			hosts = append(hosts, name)
		}
	}
	// Name the hosts the feature needs
	if len(hosts) > 0 {
		facts = append(facts, Fact{Label: "Hosts", Value: strings.Join(hosts, ", ")})
	}
	var set []string
	// Name every option the feature sets
	for _, name := range slices.Sorted(maps.Keys(f.Options)) {
		set = append(set, name+"="+f.Options[name])
	}
	// Name the options the feature sets
	if len(set) > 0 {
		facts = append(facts, Fact{Label: "Options", Value: strings.Join(set, " · ")})
	}
	return facts
}

// optionsKey names the answer of a feature's options view.
const optionsKey = "options"

// optionsView shows every option a feature offers as a row, with the value the feature sets and the one it falls back
// to, and what the highlighted one does.
func optionsView(h Home, pkg string, options []FeatureOption) Question {
	tab := Tab{Name: "Options", About: "Changes apply on the next rebuild.", Header: OptionHeader}
	// Show every option as its row
	for _, o := range options {
		value, _ := holds(h, pkg, o.Name)
		tab.Options = append(tab.Options, Option{Value: o.Name, Columns: OptionRow(o, value), Detail: o.Description})
	}
	return Question{Key: optionsKey, Kind: View, Title: "Which option?", Role: "Options", Tabs: []Tab{tab}}
}

// pickedOption hands back the option the user picked in the options view, and whether it names one.
func pickedOption(a Answers, options []FeatureOption) (FeatureOption, bool) {
	_, picked := pickedIn(a, optionsKey)
	i := slices.IndexFunc(options, func(o FeatureOption) bool { return len(picked) > 0 && o.Name == picked[0] })
	// Report a pick that misses every option
	if i < 0 {
		return FeatureOption{}, false
	}
	return options[i], true
}

// current hands back the value an installed feature gives an option, or the one the option falls back to.
func current(h Home, pkg string, o FeatureOption) string {
	// Take the value the feature sets
	if v, ok := holds(h, pkg, o.Name); ok {
		return v
	}
	return o.Default
}

// holds hands back the value an installed feature sets for an option, and whether it sets one.
func holds(h Home, pkg, name string) (string, bool) {
	// Read the options of the matching feature
	for _, f := range h.Installed {
		// Take the value of the option the feature sets
		if v, ok := f.Options[name]; f.Package == pkg && ok {
			return v, true
		}
	}
	return "", false
}

// optionKey names the answer to one option.
func optionKey(o FeatureOption) string {
	return "option:" + o.Name
}

// optionQuestion asks for an option the way it takes its value, starting from the value it holds.
func optionQuestion(o FeatureOption, value string) Question {
	q := Question{Key: optionKey(o), Title: "Which value does the option take?", Role: "Option", About: o.Description, Default: []string{value}, Numbered: true}
	// Ask by the kind of value the option takes
	switch {
	case o.Type == "boolean":
		q.Kind, q.Options = Select, []Option{{Value: "true"}, {Value: "false"}}
	case len(o.Enum) > 0:
		q.Kind = Select
		// Offer every value the option takes
		for _, v := range o.Enum {
			q.Options = append(q.Options, Option{Value: v})
		}
	default:
		q.Kind = Input
		// Show the values the option suggests, and complete to them
		if len(o.Proposals) > 0 {
			q.Example, q.Suggestions = strings.Join(o.Proposals, "  "), o.Proposals
		}
	}
	// Mark the value the option holds now
	for i := range q.Options {
		// Tag the current value
		if q.Options[i].Value == value {
			q.Options[i].Tag = "current"
		}
	}
	return q
}

// previewAll joins what every new feature brings, each secret they wait for named once.
func previewAll(h Home, ids []string) (Preview, error) {
	var all Preview
	// Preview every new feature in turn
	for _, id := range ids {
		pv, err := h.Lookup.Add(id)
		// Hand back a change that stays unknown
		if err != nil {
			return Preview{}, err
		}
		all.Hosts, all.Env = append(all.Hosts, pv.Hosts...), append(all.Env, pv.Env...)
		// Take each waiting secret once
		for _, name := range pv.Waiting {
			// Keep a secret taken already out of the list
			if !slices.Contains(all.Waiting, name) {
				all.Waiting = append(all.Waiting, name)
			}
		}
	}
	return all, nil
}

// InstalledHeader labels an installed feature's row, piped and in the feature view.
var InstalledHeader = []string{"FEATURE", "TAG", "STORE", "HOSTS"}

// InstalledRow is how an installed feature shows in a row after its name, piped or in the feature view: its tag, its
// store and the hosts it needs.
func InstalledRow(f Installed, hosts []config.Host) []Cell {
	var needs []string
	// Take every host that names the feature among its reasons
	for _, h := range hosts {
		// Take a host the feature needs
		if name, ok := needsFor(h, f.Package); ok {
			needs = append(needs, name)
		}
	}
	return []Cell{{Value: f.Tag}, {Value: path.Dir(f.Package)}, {Value: words.Or(strings.Join(needs, ", "), none)}}
}

// OptionHeader labels a feature option's row, piped and in the options view.
var OptionHeader = []string{"OPTION", "VALUE", "DEFAULT"}

// OptionRow is how a feature option shows in a row after its name, piped or in the options view: the value the
// feature sets, none where it leaves the value empty, and the one the option falls back to.
func OptionRow(o FeatureOption, value string) []Cell {
	return []Cell{{Value: words.Or(value, none)}, {Value: words.Or(o.Default, none)}}
}

// storeFacts name how many features a store offers, loading while its catalog is on its way, and how many of them
// the cage installs.
func storeFacts(h Home, store string) []Fact {
	offered := Fact{Label: "Features", State: status.Loading}
	// Count the features of a catalog read already
	if catalog, read, err := h.Lookup.Peek(store); read && err == nil {
		offered = Fact{Label: "Features", Value: strconv.Itoa(len(catalog))}
	}
	installed := 0
	// Count every installed feature the store offers
	for _, f := range h.Installed {
		// Count a feature from the store
		if path.Dir(f.Package) == store {
			installed++
		}
	}
	return []Fact{offered, {Label: "Installed from it", Value: strconv.Itoa(installed)}}
}
