package menu

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// MainScreen names the main menu among the screens.
const MainScreen = "main"

// Word is a value from the home or the user's typing and the word that stands for it in a screen's name.
type Word struct {
	Value, Word string
}

// Words are the values that stand as placeholders in the screens' names, the longest value first so a value that
// holds another stands whole.
type Words []Word

// With hands back the words with every value given standing as the word, each value taken once and an empty value
// left out.
func (w Words) With(word string, values ...string) Words {
	out := slices.Clone(w)
	// Take every value once
	for _, v := range values {
		// Skip an empty value and one taken already
		if v != "" && !slices.ContainsFunc(out, func(x Word) bool { return x.Value == v }) {
			out = append(out, Word{v, word})
		}
	}
	slices.SortStableFunc(out, func(a, b Word) int { return cmp.Compare(len(b.Value), len(a.Value)) })
	return out
}

// HomeWords are the home's own values that stand as placeholders: its hosts, its secrets, its features, its stores
// and what they offer, and its projects.
func HomeWords(h Home) Words {
	var w Words
	// Take the home's hosts
	for _, host := range h.Hosts {
		w = w.With("host", host.Name)
	}
	// Take every secret the home knows, one that holds a value apart, as its detail offers other actions
	for _, s := range h.Secrets {
		w = w.With(map[bool]string{false: "secret", true: "held-secret"}[s.Set], s.Name)
	}
	// Take every feature installed
	for _, f := range h.Installed {
		w = w.With("feature", f.Package)
	}
	// Take every store and the features it offers
	for _, s := range h.Stores {
		w = w.With("store", s)
		// Take the offers of a store whose catalog is read already
		if h.Lookup != nil {
			offers, _, _ := h.Lookup.Peek(s)
			// Take every feature the store offers, by its package and by its id
			for _, o := range offers {
				w = w.With("feature", s+"/"+o.ID, o.ID)
			}
		}
	}
	// Take every project
	for _, p := range h.Projects {
		w = w.With("repo", p)
	}
	return w
}

// Stand hands back the placeholder a value stands as, a value without one as it is.
func (w Words) Stand(v string) string {
	// Take the placeholder that matches the value
	if j := slices.IndexFunc(w, func(x Word) bool { return x.Value == v }); j >= 0 {
		return "<" + w[j].Word + ">"
	}
	return v
}

// Abstract hands back the values with each one from the home or the user's typing as its placeholder, and a hidden
// line as the value's placeholder.
func (w Words) Abstract(q Question, values []string) []string {
	// Stand a hidden line for its value
	if q.Kind == Hidden {
		return []string{"<value>"}
	}
	out := make([]string, len(values))
	// Stand every value for its placeholder
	for i, v := range values {
		out[i] = w.Stand(v)
	}
	return out
}

// Screen names the screen a question shows after the answers given to the questions asked: the main menu for the
// first, and otherwise the answers that picked its dialog joined by slashes, followed by the question's key where the
// question is the dialog's own step. A value from the home or the user's typing stands as its placeholder, so the same
// screen keeps its name in every home.
func (w Words) Screen(a Answers, asked []Question, q Question) string {
	// Name the main menu
	if len(a) == 0 {
		return MainScreen
	}
	at := w.Dialog(a, asked)
	// Name a screen that picks a dialog by the dialog alone
	if Picks(q) {
		return at
	}
	name, of, ok := strings.Cut(q.Key, ":")
	// Name a key that holds a value by its placeholder
	if ok {
		return at + "/" + name + ":" + w.Stand(of)
	}
	return at + "/" + q.Key
}

// Dialog names the dialog the answers lead into by every answer that picked it.
func (w Words) Dialog(a Answers, asked []Question) string {
	var parts []string
	// Take every answer that picked a dialog
	for i, x := range a {
		// Name the answer of a picking question
		if Picks(asked[i]) {
			parts = append(parts, w.segment(asked[i], x.Values))
		}
	}
	return strings.Join(parts, "/")
}

// Picks reports whether a question picks the dialog that follows: the main menu, a view and a detail's actions.
func Picks(q Question) bool {
	return q.Key == "do" || q.Key == "action" || q.Kind == View
}

// segment names a picking answer in a screen's name: a view's pick by its tab and row, its marks and a new order by
// the tab alone, and a choice by its value.
func (w Words) segment(q Question, values []string) string {
	abstract := w.Abstract(q, values)
	// Name a view's pick
	if q.Kind == View {
		t := q.Tabs[slices.IndexFunc(q.Tabs, func(t Tab) bool { return t.Name == values[0] })]
		// Name marks, a new order and a pick of a row or a key
		switch {
		case t.Multi:
			return t.Name + "/" + cmp.Or(strings.Join(abstract[1:], ","), "none")
		case len(values) > 1 && values[1] == Order:
			return t.Name + "/" + Order
		case len(values) < 2:
			return t.Name
		}
		return t.Name + "/" + strings.Join(abstract[1:], ",")
	}
	return strings.Join(abstract, ",")
}

// ErrNoScreen names a screen the menu reaches by no picks on the home.
var ErrNoScreen = errors.New("no screen of this name opens on the home by picks alone")

// maxPicks bounds the picks that lead to a screen, so a name the menu never reaches ends the search.
const maxPicks = 10

// At hands back the answers that open the menu at the screen a name gives, picking the group, the tab, the row and the
// action that lead there on the home, and the first row that stands as a placeholder where the name holds one. A
// screen past a question that waits for the user's answer stays out of reach.
func At(h Home, screen string) (Answers, error) {
	w := HomeWords(h)
	var find func(a Answers, asked []Question) (Answers, bool)
	find = func(a Answers, asked []Question) (Answers, bool) {
		q, done := Next(h, a)
		// End at a finished dialog and at a search that keeps picking
		if done || len(a) > maxPicks {
			return nil, false
		}
		// Hand back the answers that show the screen
		if w.Screen(a, asked, q) == screen {
			return a, true
		}
		// End at a question whose answer the user gives
		if !Picks(q) {
			return nil, false
		}
		asked = append(slices.Clone(asked), q)
		// Follow every pick whose dialog the name holds
		for _, values := range picksOn(q, w, screen) {
			next := a.With(q.Key, values)
			dialog := w.Dialog(next, asked)
			// Skip a pick that leads away from the screen
			if dialog != screen && !strings.HasPrefix(screen, dialog+"/") {
				continue
			}
			// Hand back the answers once the pick leads to the screen
			if found, ok := find(next, asked); ok {
				return found, true
			}
		}
		return nil, false
	}
	// Hand back the answers of a screen the picks reach
	if a, ok := find(nil, nil); ok {
		return a, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrNoScreen, screen)
}

// picksOn are the picks a picking question takes toward a screen: every option of a choice, and on every tab of a
// view the tab alone, each key, each row, a new order, and the marks the screen's name holds.
func picksOn(q Question, w Words, screen string) [][]string {
	var out [][]string
	// Answer a choice by its options
	if q.Kind != View {
		// Pick every option
		for _, o := range q.Options {
			out = append(out, []string{o.Value})
		}
		return out
	}
	// Pick on every tab
	for _, t := range q.Tabs {
		out = append(out, []string{t.Name})
		// Act on every key of the tab
		for _, k := range t.Keys {
			out = append(out, []string{t.Name, k.Value})
		}
		// Mark the rows the name holds on a tab that takes marks
		if t.Multi {
			out = append(out, append([]string{t.Name}, marked(t, w, screen)...))
			continue
		}
		// Pick every row
		for _, o := range t.Options {
			out = append(out, []string{t.Name, o.Value})
		}
		// Keep the order of the rows on a tab that lets rows move
		if t.Reorder && len(t.Options) > 0 {
			order := []string{t.Name, Order, t.Options[0].Value}
			// Take every row's value in the order it stands
			for _, o := range t.Options {
				order = append(order, o.Value)
			}
			out = append(out, order)
		}
	}
	return out
}

// marked are the rows of a tab the screen's name marks, each named by its value or its placeholder in the part of
// the name that follows the tab.
func marked(t Tab, w Words, screen string) []string {
	var named []string
	parts := strings.Split(screen, "/")
	// Take the marks that follow the tab's name
	if i := slices.Index(parts, t.Name); i >= 0 && i+1 < len(parts) && parts[i+1] != "none" {
		named = strings.Split(parts[i+1], ",")
	}
	var out []string
	// Mark the first row that answers each name
	for _, name := range named {
		// Take a row the name gives by value or by placeholder
		if j := slices.IndexFunc(t.Options, func(o Option) bool {
			return !slices.Contains(out, o.Value) && w.Stand(o.Value) == name
		}); j >= 0 {
			out = append(out, t.Options[j].Value)
		}
	}
	return out
}
