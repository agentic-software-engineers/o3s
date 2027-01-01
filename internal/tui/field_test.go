package tui

import (
	"fmt"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// press sends keys to a field and hands back where it ends and the last outcome.
func press(f field, msgs ...tea.Msg) (field, result) {
	var r result
	// Send every key in turn
	for _, msg := range msgs {
		f, r, _ = f.Update(msg)
	}
	return f, r
}

// features is a long store's list as the feature question offers it.
var features = menu.Question{Key: "feature", Kind: menu.Multi, Title: "Features", Options: longer([]menu.Option{{Value: "claude-code"}, {Value: "codex"}, {Value: "go"}, {Value: "golangci-lint"}, {Value: "rust"}})}

// groups is a long choice of groups with details.
var groups = menu.Question{Key: "do", Kind: menu.Select, Title: "What do you want to do?", Options: longer([]menu.Option{{Value: "firewall", Detail: "allow hosts"}, {Value: "secret", Detail: "values"}, {Value: "store", Detail: "stores"}})}

// A long list names how many options wait above and below its window, within the height it has.
func TestListNamesTheOptionsBeyondItsWindow(t *testing.T) {
	q := menu.Question{Key: "feature", Kind: menu.Multi, Title: "Features"}
	// Offer more options than the window holds
	for i := range paneLines * 2 {
		q.Options = append(q.Options, menu.Option{Value: fmt.Sprintf("feature-%02d", i)})
	}
	f := field(newMulti(q))
	top := stripped(f.View(usualWidth, paneLines))
	// Move the cursor to the middle of the list
	for range paneLines {
		f, _, _ = f.Update(down)
	}

	middle := stripped(f.View(usualWidth, paneLines))

	// Require the counts beyond the window, each view within its height
	if !strings.Contains(top, "↓ ") || strings.Contains(top, "↑ ") || strings.Count(top, "\n") >= paneLines {
		t.Errorf("top view lacks a count below alone within %d lines:\n%s", paneLines, top)
	}
	// Require both counts in the middle
	if !strings.Contains(middle, "↑ ") || !strings.Contains(middle, "↓ ") || strings.Count(middle, "\n") >= paneLines {
		t.Errorf("middle view lacks the counts above and below within %d lines:\n%s", paneLines, middle)
	}
}

// A choice filters as the user types, takes the highlighted option on Enter, and starts on its default.
func TestChoiceFiltersAndTakesTheHighlightedOption(t *testing.T) {
	_, filtered := press(newChoice(groups), keys("st", enter)...)
	q := groups
	q.Default = []string{"secret"}
	_, defaulted := press(newChoice(q), enter)

	got := [][]string{filtered.values, defaulted.values}

	// Report answers that differ
	if diff := cmp.Diff([][]string{{"store"}, {"secret"}}, got); diff != "" {
		t.Errorf("answers (-want +got):\n%s", diff)
	}
}

// Esc clears a filter first, and steps back on an empty one, in every list.
func TestListsClearTheFilterBeforeTheyStepBack(t *testing.T) {
	// Check the choice and the multi-select alike
	for _, f := range []field{newChoice(groups), newMulti(features)} {
		_, cleared := press(f, keys("s", esc)...)
		_, stepped := press(f, keys("s", esc, esc)...)

		// Require the filter cleared with the field still open, then a step back
		if cleared.outcome != open || stepped.outcome != back {
			t.Errorf("%T: esc = %v then %v, want open then back", f, cleared.outcome, stepped.outcome)
		}
	}
}

// shortList and longList are how many rows a list holds that fits the smallest screen, and one that runs past it.
const shortList, longList = 3, 20

// rows are as many options as given, each named apart.
func rows(n int) []menu.Option {
	out := make([]menu.Option, n)
	// Name every row apart
	for i := range out {
		out[i] = menu.Option{Value: fmt.Sprintf("row-%02d", i)}
	}
	return out
}

// longer adds rows past the options given until the list runs past the smallest screen.
func longer(options []menu.Option) []menu.Option {
	return append(slices.Clone(options), rows(longList)[len(options):]...)
}

// lists are a choice, a multi-select and a view, each holding as many rows as given.
func lists(n int) []field {
	return []field{
		newChoice(menu.Question{Key: "pick", Kind: menu.Select, Title: "Pick", Options: rows(n)}),
		newMulti(menu.Question{Key: "mark", Kind: menu.Multi, Title: "Mark", Options: rows(n)}),
		newView(menu.Question{Key: "view", Kind: menu.View, Title: "View", Tabs: []menu.Tab{{Name: "Rows", Options: rows(n)}}}),
	}
}

// searched types a letter into a list the way its kind searches, and hands back the filter it leaves.
func searched(f field) string {
	f, _ = press(f, keys("/", "r")...)
	return listOf(f).filter
}

// A list that fits the smallest screen offers no search, neither filtering what the user types nor naming it.
func TestAShortListOffersNoSearch(t *testing.T) {
	fields := lists(shortList)

	// Check every kind of list
	for _, f := range fields {
		hints := stripped(footer(usualWidth, true, f.Keys()))
		filter := searched(f)

		// Require an empty filter and hints free of search
		if filter != "" || strings.Contains(hints, "search") {
			t.Errorf("%T: filter %q, hints %q, want neither", f, filter, hints)
		}
	}
}

// A list that runs past the smallest screen offers search, filtering what the user types and naming it.
func TestALongListOffersSearch(t *testing.T) {
	fields := lists(longList)

	// Check every kind of list
	for _, f := range fields {
		hints := stripped(footer(usualWidth, true, f.Keys()))
		filter := searched(f)

		// Require the filter typed and the hints naming search
		if !strings.HasSuffix(filter, "r") || !strings.Contains(hints, "search") {
			t.Errorf("%T: filter %q, hints %q, want both", f, filter, hints)
		}
	}
}

// A multi-select marks while filtering, keeps the filter after a mark, and hands back the marks in order.
func TestMultiMarksWhileFiltering(t *testing.T) {
	f, _ := press(newMulti(features), keys("ru", space)...)
	_, r := press(f, keys(esc, "cl", space, enter)...)

	// Require the filter kept after a mark
	if m := f.(multi); m.filter != "ru" {
		t.Errorf("filter = %q, want ru", m.filter)
	}
	// Require the marks in the store's order
	if diff := cmp.Diff([]string{"claude-code", "rust"}, r.values); diff != "" || r.outcome != answered {
		t.Errorf("answer (-want +got):\n%s", diff)
	}
}

// Enter on empty marks takes the highlighted option, and the defaults start marked.
func TestMultiTakesTheHighlightedOptionOrTheDefaults(t *testing.T) {
	_, highlighted := press(newMulti(features), down, down, enter)
	q := features
	q.Default = []string{"go"}
	_, defaulted := press(newMulti(q), enter)

	got := [][]string{highlighted.values, defaulted.values}

	// Report answers that differ
	if diff := cmp.Diff([][]string{{"go"}, {"go"}}, got); diff != "" {
		t.Errorf("answers (-want +got):\n%s", diff)
	}
}

// A text field names Enter as confirming the line it takes.
func TestTextNamesEnterAsConfirming(t *testing.T) {
	f := newText(menu.Question{Key: "ports", Kind: menu.Input, Title: "Ports"}, true)

	got := stripped(footer(usualWidth, true, f.Keys()))

	// Require Enter named as confirming
	if want := "enter confirm · esc back"; got != want {
		t.Errorf("keys = %q, want %q", got, want)
	}
}

// A shown text starts from its default, and a hidden one starts empty and shows dots.
func TestTextStartsFromItsDefault(t *testing.T) {
	ports := menu.Question{Key: "ports", Kind: menu.Input, Title: "Ports", Default: []string{strconv.Itoa(fixture.Port)}}
	value := menu.Question{Key: "value", Kind: menu.Hidden, Title: "Value", Default: []string{fixture.SecretValue}}

	_, kept := press(newText(ports, true), enter)
	f, typedValue := press(newText(value, true), keys("abc", enter)...)

	// Require the default kept, and the hidden value typed alone
	if diff := cmp.Diff([][]string{{strconv.Itoa(fixture.Port)}, {"abc"}}, [][]string{kept.values, typedValue.values}); diff != "" {
		t.Errorf("answers (-want +got):\n%s", diff)
	}
	// Require the hidden value shown as dots
	if view := stripped(f.View(narrow, paneLines)); !containsFold(view, "•••") {
		t.Errorf("hidden view = %q, want dots", view)
	}
}

// A confirmation answers on its numbers, y or n at once, and on Enter with the one the arrows chose, the refusal by
// default.
func TestConfirmAnswersYesOrNo(t *testing.T) {
	apply := menu.Question{Key: "apply", Kind: menu.Confirm, Title: "Apply?"}

	_, plain := press(newConfirm(apply), enter)
	_, moved := press(newConfirm(apply), down, enter)
	_, typedYes := press(newConfirm(apply), keys("y")...)
	_, one := press(newConfirm(apply), keys("1")...)
	_, two := press(newConfirm(apply), keys("2")...)

	got := [][]string{plain.values, moved.values, typedYes.values, one.values, two.values}

	// Report answers that differ
	if diff := cmp.Diff([][]string{{no}, {yes}, {yes}, {yes}, {no}}, got); diff != "" {
		t.Errorf("answers (-want +got):\n%s", diff)
	}
	// Require both answers numbered, the one chosen pointed at
	if view := stripped(newConfirm(apply).View(usualWidth, paneLines)); !strings.Contains(view, "  1. Yes") || !strings.Contains(view, "❯ 2. No") {
		t.Errorf("view:\n%s", view)
	}
}

// A digit picks the option it numbers at once, where the options are numbered.
func TestChoicePicksANumberedOption(t *testing.T) {
	q := menu.Question{Key: "ports", Kind: menu.Select, Title: "Ports", Numbered: true, Options: []menu.Option{{Value: port}, {Value: bothPorts}}}

	_, r := press(newChoice(q), keys("2")...)

	// Require the second option taken
	if r.outcome != answered || !cmp.Equal([]string{bothPorts}, r.values) {
		t.Errorf("answer = %v, want 22,443", r)
	}
	// Require the options numbered
	if view := stripped(newChoice(q).View(usualWidth, paneLines)); !strings.Contains(view, "1. 443") || !strings.Contains(view, "2. 22,443") {
		t.Errorf("view:\n%s", view)
	}
}

// A detail shows its facts above its actions, which typing leaves as they are.
func TestChoiceShowsADetailsFacts(t *testing.T) {
	q := menu.Question{Key: "action", Kind: menu.Select, Title: fixture.Host, Facts: []menu.Fact{{Label: "Ports", Value: port}, {Label: "Needed by", Value: "user"}}, Options: []menu.Option{{Value: "remove", Label: "Remove"}, {Value: "+back", Label: "Back"}}}

	f, _ := press(newChoice(q), keys("zzz")...)

	view := stripped(f.View(usualWidth, paneLines))
	// Require the facts lined up and every action, unfiltered
	if !strings.Contains(view, "Ports       443") || !strings.Contains(view, "Needed by   user") || !strings.Contains(view, "Remove") || !strings.Contains(view, "Back") {
		t.Errorf("view:\n%s", view)
	}
}

// A text field reads the line as the user types, naming the rule it breaks, and holds Enter until it reads.
func TestTextChecksTheLineAsItIsTyped(t *testing.T) {
	q := menu.Question{Key: "hosts", Kind: menu.Input, Title: "Hosts", Example: fixture.Host, Check: func(s string) (string, error) {
		// Turn away a line with a space in a name
		if strings.Contains(s, "!") {
			return "", fmt.Errorf("%q is not a host name", s)
		}
		return "1 host", nil
	}}

	bad, held := press(newText(q, true), keys("bad!", enter)...)
	good, taken := press(newText(q, true), keys(fixture.Host, enter)...)

	// Require the bad line held with its rule named, and the good one taken with its reading
	if held.outcome != open || !strings.Contains(stripped(bad.View(usualWidth, paneLines)), "✗ invalid · \"bad!\" is not a host name") {
		t.Errorf("bad line = %v, view:\n%s", held, stripped(bad.View(usualWidth, paneLines)))
	}
	// Require the good line taken
	if taken.outcome != answered || !cmp.Equal([]string{fixture.Host}, taken.values) {
		t.Errorf("good line = %v, want %s taken", taken, fixture.Host)
	}
	// Require the example shown and the reading named
	if view := stripped(good.View(usualWidth, paneLines)); !strings.Contains(view, "e.g. "+fixture.Host) {
		t.Errorf("view lacks the example:\n%s", view)
	}
	reading, _ := press(newText(q, true), keys(fixture.Host)...)
	// Require the reading named while the line holds
	if view := stripped(reading.View(usualWidth, paneLines)); !strings.Contains(view, "✓ valid · 1 host") {
		t.Errorf("view lacks the reading:\n%s", view)
	}
}

// aView is a view of two tabs: hosts past the smallest screen the user picks from with a key that acts, and features the user marks.
var aView = menu.Question{Key: "view", Kind: menu.View, Title: "Firewall", Tabs: []menu.Tab{
	{Name: "Allowed", About: "The cage reaches only these hosts.", Options: longer([]menu.Option{{Value: "+add", Label: "+ Allow a host…"}, {Value: fixture.Host, Columns: []menu.Cell{{Value: port}}}, {Value: fixture.OtherHost, Columns: []menu.Cell{{Value: bothPorts}}}}), Keys: []menu.Key{{Key: "p", Help: "prune expired", Value: "+prune"}}},
	{Name: "Discover", Multi: true, Options: []menu.Option{{Value: fixture.Feature}, {Value: fixture.OtherFeature}}, Marked: []string{fixture.OtherFeature}, Empty: "No store offers a feature."},
}}

// A view picks a row on its tab, switches tabs both ways around, hands back the marks of a tab that takes them, and
// answers with a tab's own key.
func TestViewPicksSwitchesMarksAndActs(t *testing.T) {
	_, picked := press(newView(aView), down, enter)
	_, marked := press(newView(aView), right, space, enter)
	_, around := press(newView(aView), right, right, enter)
	_, acted := press(newView(aView), keys("p")...)

	got := [][]string{picked.values, marked.values, around.values, acted.values}

	// Report answers that differ
	if diff := cmp.Diff([][]string{{"Allowed", fixture.Host}, {"Discover", fixture.Feature, fixture.OtherFeature}, {"Allowed", "+add"}, {"Allowed", "+prune"}}, got); diff != "" {
		t.Errorf("answers (-want +got):\n%s", diff)
	}
}

// A view searches once / opens its box, Esc clearing the search before it steps back.
func TestViewSearchesAfterTheSlash(t *testing.T) {
	f, _ := press(newView(aView), keys("/", "org")...)
	_, r := press(f, enter, enter)
	_, cleared := press(f, esc)
	_, stepped := press(f, esc, esc)

	// Require the search to keep the matching row and Enter to take it
	if !cmp.Equal([]string{"Allowed", fixture.OtherHost}, r.values) {
		t.Errorf("after the search = %v, want %s", r.values, fixture.OtherHost)
	}
	// Require Esc to clear the search first, then step back
	if cleared.outcome != open || stepped.outcome != back {
		t.Errorf("esc = %v then %v, want open then back", cleared.outcome, stepped.outcome)
	}
	// Require the search box with what the user typed
	if view := stripped(f.View(usualWidth, usualHeight)); !strings.Contains(view, "⌕ org") {
		t.Errorf("view:\n%s", view)
	}
}

// A search in the home's Hosts tab reads the rows the firewall's own view shows, so the group's name finds none.
func TestTheHomeSearchReadsTheGroupsOwnRows(t *testing.T) {
	q, _ := menu.Next(homeNamed(t, "running"), nil)
	i := slices.IndexFunc(q.Tabs, func(tab menu.Tab) bool { return tab.Name == "Hosts" })
	// Stop where the home lacks the hosts
	if i < 0 {
		t.Fatal("home lacks the Hosts tab")
	}
	l := list{options: q.Tabs[i].Options, filter: "firewall"}

	// Require no row for the group's name
	if got := l.shown(); len(got) > 0 {
		t.Errorf("search for the group's name = %v, want no row", got)
	}
}

// A view's tab that lets rows move takes a row up on m, moves it within the view, and on Enter answers the row and
// the new order.
func TestViewCarriesARowAndDropsIt(t *testing.T) {
	q := aView
	q.Tabs = []menu.Tab{{Name: "Installed", Reorder: true, Options: []menu.Option{{Value: fixture.Feature}, {Value: fixture.OtherFeature}, {Value: fixture.ThirdFeature}}}}

	f, r := press(newView(q), typed("m")[0], down, down)

	// Require the row moved in the view, the field still open, and the keys that carry it
	if view := stripped(f.View(usualWidth, usualHeight)); r.outcome != open || !strings.Contains(view, "↕ "+fixture.Feature) || strings.Index(view, fixture.ThirdFeature) > strings.Index(view, fixture.Feature) {
		t.Errorf("outcome %v, view:\n%s", r.outcome, view)
	}
	// Require the footer of a held row
	if help := stripped(footer(usualWidth, true, f.Keys())); help != "↑/↓ move · enter select · esc back" {
		t.Errorf("keys = %q", help)
	}

	_, r = press(f, enter)

	// Require the row and the new order
	if want := []string{"Installed", menu.Order, fixture.Feature, fixture.OtherFeature, fixture.ThirdFeature, fixture.Feature}; !cmp.Equal(want, r.values) {
		t.Errorf("answer = %v, want %v", r.values, want)
	}
}

// Ctrl+arrows pick a row up and move it at once, Esc puts it back, and a row dropped in place leaves the field open.
func TestViewPutsARowBack(t *testing.T) {
	q := aView
	q.Tabs = []menu.Tab{{Name: "Installed", Reorder: true, Options: []menu.Option{{Value: fixture.Feature}, {Value: fixture.OtherFeature}}}}

	back, r := press(newView(q), tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl}, esc)

	// Require the first order, the cursor on the row, and the field still open
	if view := stripped(back.View(usualWidth, usualHeight)); r.outcome != open || !strings.Contains(view, "❯ "+fixture.Feature) || strings.Index(view, fixture.OtherFeature) < strings.Index(view, fixture.Feature) {
		t.Errorf("outcome %v, view:\n%s", r.outcome, view)
	}

	_, r = press(newView(q), typed("m")[0], down, tea.KeyPressMsg{Code: tea.KeyUp}, enter)

	// Require the field still open for a row dropped where it was
	if r.outcome != open {
		t.Errorf("dropped in place = %v, want no answer", r.values)
	}
}

// A view shows its tabs, what the tab holds, the rows with their columns lined up, and what an empty tab says.
func TestViewShowsTheTabsAndTheRows(t *testing.T) {
	f := newView(aView)
	empty := aView
	empty.Tabs = []menu.Tab{aView.Tabs[0], {Name: "Discover", Empty: "No store offers a feature."}}

	e, _ := press(newView(empty), right)
	view := drawn(f, usualWidth, usualHeight)

	// Require the tab bar, the about line, the search box and the rows lined up
	for _, want := range []string{"Firewall", "Allowed", "Discover", "The cage reaches only these hosts.", "⌕ Search…", "❯ + Allow a host…"} {
		// Report a part the view lacks
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
	// Require the columns lined up across the rows
	if host, other := strings.Index(view, fixture.Host), strings.Index(view, fixture.OtherHost); strings.Index(view[host:], port) != strings.Index(view[other:], bothPorts) {
		t.Errorf("columns differ in where they start:\n%s", view)
	}
	// Require what an empty tab says
	if view := stripped(e.View(usualWidth, usualHeight)); !strings.Contains(view, "No store offers a feature.") {
		t.Errorf("empty tab:\n%s", view)
	}
}

// A list says what the highlighted option is below it alone, so every other option takes one line.
func TestListSaysWhatTheHighlightedOptionIs(t *testing.T) {
	q := menu.Question{Key: "feature", Kind: menu.Select, Title: "Features", Options: []menu.Option{
		{Value: fixture.Feature, Detail: "Installs the tool"},
		{Value: fixture.OtherFeature, Detail: "Installs another tool"},
		{Value: fixture.ThirdFeature, Detail: "Installs Go"},
	}}

	f, _ := press(newChoice(q), down)

	// Require the detail of the highlighted option alone, below it
	if view := stripped(f.View(usualWidth, usualHeight)); !strings.Contains(view, fixture.OtherFeature+"\n    Installs another tool") || strings.Contains(view, "Installs the tool") || strings.Contains(view, "Installs Go") {
		t.Errorf("view:\n%s", view)
	}
}

// A list labels only the columns its rows hold, so a column no shown row fills shows no label.
func TestListLabelsOnlyTheColumnsItsRowsHold(t *testing.T) {
	l := list{header: []string{"FEATURE", "STORE", "STATE"}, options: []menu.Option{{Value: fixture.Feature, Columns: []menu.Cell{{Value: fixture.Store}}}}}

	got := stripped(strings.Join(l.view(usualWidth, usualHeight), "\n"))

	// Require the labels of the label and the store alone
	if !strings.HasPrefix(got, "  FEATURE   STORE\n") {
		t.Errorf("view:\n%s", got)
	}
}

// A list that holds only an action row, without a column, shows no labels above it.
func TestAListOfAnActionAloneShowsNoLabels(t *testing.T) {
	l := list{header: []string{"HOST", "PORTS"}, options: []menu.Option{{Value: "+add", Label: "+ Allow a host…"}}}

	got := stripped(strings.Join(l.view(usualWidth, usualHeight), "\n"))

	// Require the action row alone
	if got != "❯ + Allow a host…" {
		t.Errorf("view:\n%s", got)
	}
}

// A numbered list lines the label of every row up, a row past the ninth without its number included.
func TestANumberedListLinesEveryLabelUp(t *testing.T) {
	var options []menu.Option
	// Offer more options than digits pick
	for i := range 10 {
		options = append(options, menu.Option{Value: fmt.Sprintf("%s-%02d", fixture.Feature, i)})
	}
	l := list{numbered: true, options: options}

	lines := l.view(usualWidth, usualHeight)

	first, _, _ := strings.Cut(stripped(lines[0]), fixture.Feature)
	tenth, _, _ := strings.Cut(stripped(lines[9]), fixture.Feature)
	// Require the tenth label where the first one stands
	if ansi.StringWidth(first) != ansi.StringWidth(tenth) {
		t.Errorf("labels out of line:\n%s\n%s", lines[0], lines[9])
	}
}

// A list shows an option's badge beside its label and lines every column up past it.
func TestListShowsABadgeBesideTheLabel(t *testing.T) {
	q := menu.Question{Key: "feature", Kind: menu.Select, Title: "Features", Options: []menu.Option{
		{Value: fixture.Feature, Badge: "recommended", Columns: []menu.Cell{{Value: "the tool"}}},
		{Value: fixture.OtherFeature, Columns: []menu.Cell{{Value: "another tool"}}},
	}}

	lines := strings.Split(strings.ReplaceAll(stripped(newChoice(q).View(usualWidth, usualHeight)), "❯", " "), "\n")

	// Require the badge beside the first label
	if !strings.Contains(lines[0], fixture.Feature+"   recommended ") {
		t.Errorf("first row lacks its badge: %q", lines[0])
	}
	// Require both columns in line
	if strings.Index(lines[0], "the tool") != strings.Index(lines[1], "another tool") {
		t.Errorf("columns out of line:\n%s\n%s", lines[0], lines[1])
	}
}

// A list shows an option's tag as a dim word beside its label, apart from the lit badge.
func TestListShowsATagAsADimWord(t *testing.T) {
	q := menu.Question{Key: "option:mode", Kind: menu.Select, Title: "mode", Options: []menu.Option{{Value: fixture.Feature}, {Value: fixture.OtherFeature, Tag: "current"}}}

	view := newChoice(q).View(usualWidth, usualHeight)

	// Require the tag dim beside its label, and no badge
	if !strings.Contains(view, fixture.OtherFeature+"  "+dim.Render("current")) || strings.Contains(view, tabOn.Render(" current ")) {
		t.Errorf("view:\n%q", view)
	}
}

// A line of text completes what the user typed to a value the question suggests on Tab.
func TestTextCompletesToASuggestion(t *testing.T) {
	q := menu.Question{Key: "option:version", Kind: menu.Input, Title: "version", Suggestions: []string{fixture.MinorTag, fixture.FloatingTag}}

	_, r := press(newText(q, true), append(typed(fixture.FloatingTag[:2]), tea.KeyPressMsg{Code: tea.KeyTab}, enter)...)

	// Require the whole value the start completed to
	if !cmp.Equal([]string{fixture.FloatingTag}, r.values) {
		t.Errorf("answer = %v, want %s", r.values, fixture.FloatingTag)
	}
}

// A row longer than the screen ends in an ellipsis within the width.
func TestListCutsALongRow(t *testing.T) {
	q := menu.Question{Key: "feature", Kind: menu.Select, Title: "Features", Options: []menu.Option{{Value: "tool", Detail: strings.Repeat("does a lot ", 20)}}}

	view := stripped(newChoice(q).View(narrow, paneLines))

	// Require every line within the width, the long one cut
	for line := range strings.SplitSeq(view, "\n") {
		// Report a line wider than the screen
		if len([]rune(line)) > narrow {
			t.Errorf("line %q wider than %d", line, narrow)
		}
	}
	// Require the cut named with an ellipsis
	if !strings.Contains(view, "…") {
		t.Errorf("view lacks the ellipsis:\n%s", view)
	}
}

// A tab's header labels the columns in line with the rows, past the room a mark takes.
func TestViewLabelsItsColumns(t *testing.T) {
	q := aView
	q.Tabs = []menu.Tab{
		{Name: "Allowed", Header: []string{"HOST", "PORTS"}, Options: aView.Tabs[0].Options[1:]},
		{Name: "Discover", Header: []string{"FEATURE", "STORE"}, Multi: true, Options: []menu.Option{{Value: fixture.Feature, Columns: []menu.Cell{{Value: fixture.Store}}}}},
	}
	f := newView(q)
	marked, _ := press(f, right)

	view := strings.Split(stripped(f.View(usualWidth, usualHeight)), "\n")
	markedView := strings.Split(stripped(marked.View(usualWidth, usualHeight)), "\n")

	// Require the header's columns where the rows' columns start
	if header, row := lineWith(view, "HOST"), lineWith(view, fixture.Host); column(header, "PORTS") != column(row, port) {
		t.Errorf("header %q and row %q differ in where the column starts", header, row)
	}
	// Require the header past the room a mark takes
	if header, row := lineWith(markedView, "FEATURE"), lineWith(markedView, fixture.Feature); column(header, "FEATURE") != column(row, fixture.Feature) {
		t.Errorf("header %q and row %q differ in where the label starts", header, row)
	}
}

// lineWith hands back the first line that holds a text.
func lineWith(lines []string, text string) string {
	// Look at every line
	for _, l := range lines {
		// Take the line that holds the text
		if strings.Contains(l, text) {
			return l
		}
	}
	return ""
}

// column is the screen column a text starts at in a line, and -1 for a line lacking it.
func column(line, text string) int {
	before, _, found := strings.Cut(line, text)
	// Report a line lacking the text
	if !found {
		return -1
	}
	return ansi.StringWidth(before)
}

// A scrolled list keeps its window while the cursor moves back up inside it, and moves it once the cursor leaves it.
func TestListKeepsItsWindowUntilTheCursorLeavesIt(t *testing.T) {
	q := menu.Question{Key: "feature", Kind: menu.Multi, Title: "Features"}
	// Offer more options than the window holds
	for i := range paneLines * 2 {
		q.Options = append(q.Options, menu.Option{Value: fmt.Sprintf("feature-%02d", i)})
	}
	f := field(newMulti(q))
	step := func(k tea.KeyPressMsg) string {
		f, _, _ = f.Update(k)
		f = f.Fit(usualWidth, paneLines)
		return stripped(f.View(usualWidth, paneLines))
	}
	// Scroll the window down past its first rows
	for range paneLines + 2 {
		step(down)
	}
	scrolled := step(down)

	inside := step(up)
	// Move the cursor to the window's first row and past it
	for range strings.Count(scrolled, "feature-") - 2 {
		step(up)
	}
	left := step(up)

	// Require the window kept while the cursor moves inside it, and moved once the cursor leaves it
	if first(scrolled) != first(inside) || first(left) == first(inside) {
		t.Errorf("first rows = %q, %q, %q, want the first two equal and the third above them", first(scrolled), first(inside), first(left))
	}
}

// A filter that keeps fewer rows than the window held brings the window back to the rows it keeps.
func TestListBringsItsWindowBackWhenAFilterNarrowsIt(t *testing.T) {
	q := menu.Question{Key: "feature", Kind: menu.Multi, Title: "Features"}
	// Offer more options than the window holds
	for i := range paneLines * 2 {
		q.Options = append(q.Options, menu.Option{Value: fmt.Sprintf("feature-%02d", i)})
	}
	f := field(newMulti(q))
	// Scroll the window down past its first rows
	for range paneLines * 2 {
		f, _, _ = f.Update(down)
		f = f.Fit(usualWidth, paneLines)
	}
	f, _ = press(f, keys("1")...)
	f = f.Fit(usualWidth, paneLines)

	view := stripped(f.View(usualWidth, paneLines))

	// Require the first row the filter keeps under the cursor
	if !strings.Contains(view, "❯ [ ] feature-01") {
		t.Errorf("view lacks the first row the filter keeps under the cursor:\n%s", view)
	}
}

// first is the first option a view shows.
func first(view string) string {
	// Find the first line with an option
	for line := range strings.SplitSeq(view, "\n") {
		// Take the line that names an option
		if strings.Contains(line, "feature-") {
			return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "❯"))
		}
	}
	return ""
}

// ink is the color a text field draws its prompt and its cursor in.
func ink(f field) []color.Color {
	st := f.(text).input.styles
	return []color.Color{st.Prompt.GetForeground(), st.Cursor.GetForeground()}
}

// A text field draws its prompt and its cursor to stand out on the background it is drawn on, and follows the
// background the terminal names once it names one.
func TestTextStandsOutOnItsBackground(t *testing.T) {
	q := menu.Question{Key: "name", Kind: menu.Input, Title: "Name"}
	light, dark := lipgloss.Color("0"), lipgloss.Color("7")

	onDark := ink(newText(q, true))
	onLight := ink(newText(q, false))
	followed, _ := press(newText(q, true), tea.BackgroundColorMsg{Color: color.White})

	// Require light ink on a dark background and dark ink on a light one, the field following the terminal
	if diff := cmp.Diff([][]color.Color{{dark, dark}, {light, light}, {light, light}}, [][]color.Color{onDark, onLight, ink(followed)}); diff != "" {
		t.Errorf("ink on dark, light, and after the terminal named white (-want +got):\n%s", diff)
	}
}

// Every field says what Esc does in the state it is in, the outcome Update gives on Esc, and stays as it was.
func TestEveryFieldSaysWhatEscDoes(t *testing.T) {
	reorder := aView
	reorder.Tabs = []menu.Tab{{Name: "Installed", Reorder: true, Options: []menu.Option{{Value: fixture.Feature}, {Value: fixture.OtherFeature}}}}
	cases := map[string]field{
		"choice":             newChoice(groups),
		"filtered choice":    after(press(newChoice(groups), keys("s")...)),
		"multi":              newMulti(features),
		"filtered multi":     after(press(newMulti(features), keys("s")...)),
		"text":               newText(menu.Question{Key: "name", Kind: menu.Input, Title: "Name"}, true),
		"confirm":            newConfirm(menu.Question{Key: "apply", Kind: menu.Confirm, Title: "Apply?"}),
		"checklist":          newChecklist(places),
		"review":             newReview(allowReview),
		"typed review":       newReview(projectRemoval),
		"view":               newView(aView),
		"searching view":     after(press(newView(aView), keys("/", "org")...)),
		"filtered view":      after(press(newView(aView), keys("/", "org", enter)...)),
		"view holding a row": after(press(newView(reorder), typed("m")...)),
	}
	// Check every field in every state
	for name, f := range cases {
		before := stripped(f.View(usualWidth, usualHeight))

		said := f.Escape()

		_, r := press(f, esc)
		// Require the outcome Update gives on Esc
		if said != r.outcome {
			t.Errorf("%s: Escape = %v, Update on esc = %v", name, said, r.outcome)
		}
		// Require the field drawn as it was
		if now := stripped(f.View(usualWidth, usualHeight)); now != before {
			t.Errorf("%s: view changed after Escape:\n%s", name, now)
		}
	}
}

// after is the field the keys leave.
func after(f field, _ result) field {
	return f
}
