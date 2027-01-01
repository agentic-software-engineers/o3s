package menu

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// MainScreen names the home view among the screens.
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
	// Take every job
	for _, j := range h.Jobs {
		w = w.With("job", j.Name)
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

// Screen names the screen a question shows after the answers given to the questions asked: the home view for the
// first, and otherwise the answers that picked its dialog joined by slashes, followed by the question's key where the
// question is the dialog's own step. A value from the home or the user's typing stands as its placeholder, so the same
// screen keeps its name in every home.
func (w Words) Screen(a Answers, asked []Question, q Question) string {
	// Name the home view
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

// Picks reports whether a question picks the dialog that follows: the home view, a view and a detail's actions.
func Picks(q Question) bool {
	return q.Key == "do" || q.Key == "action" || q.Kind == View
}

// Trails reports whether a question's answer joins the trail: one that picks the dialog that follows, and one that
// names what the dialog goes on with.
func Trails(q Question) bool {
	return Picks(q) || q.Names
}

// segment names a picking answer in a screen's name: a view's pick by its tab and row, its marks and a new order by
// the tab alone, and a choice by its value.
func (w Words) segment(q Question, values []string) string {
	// Name a pick in the home view as the group's own view names it, by the group it leads into, the tab and the row
	if q.Key == "do" && q.Kind == View {
		return w.routedSegment(values)
	}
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

// Ways a screen of the map opens from its path, beside opening at the screen itself.
const (
	// Runs marks a screen that shows once a dialog's commands ran, which opens at the dialog's first question that
	// takes typing, or at its last question, so opening a screen leaves the home as it is.
	Runs = "runs"
	// Typing marks a screen past a question that takes typing, which opens at that question, so every value the
	// dialog takes is the user's own.
	Typing = "typing"
	// Machine marks a screen that opens on a machine home alone.
	Machine = "machine"
)

// ErrNoRow names a path that picks a row the home lacks.
var ErrNoRow = errors.New("the home holds no row the screen needs")

// ErrOffPath names a path the menu asks other questions on.
var ErrOffPath = errors.New("the menu asks another question than the path answers")

// Choices reports whether a question offers choices, which may be rows of the home.
func Choices(q Question) bool {
	return q.Kind == Select || q.Kind == Multi || q.Kind == View
}

// Replay gives the answers of a path on the home, each placeholder of a choice as the first row of the home that
// stands as it, and hands back the answers the menu opens at.
func Replay(h Home, path Answers) (Answers, error) {
	w := HomeWords(h)
	var a Answers
	// Give every answer of the path
	for _, step := range path {
		q, done := Next(h, a)
		// Turn away a path the menu asks along differently
		if done || q.Key != step.Key {
			return nil, fmt.Errorf("%w: %s after %d answers", ErrOffPath, step.Key, len(a))
		}
		values := slices.Clone(step.Values)
		// Take the home's row for every placeholder of a choice
		for i, v := range values {
			// Keep a value that stands for itself
			if !Choices(q) || !isPlaceholder(v) {
				continue
			}
			row, ok := rowFor(q, values[0], w, v)
			// Name the row the home lacks
			if !ok {
				return nil, fmt.Errorf("%w: %s for %s", ErrNoRow, v, q.Key)
			}
			values[i] = row
		}
		a = a.With(step.Key, values)
	}
	return a, nil
}

// isPlaceholder reports whether a value is a placeholder's word in angle brackets.
func isPlaceholder(v string) bool {
	return len(v) > 2 && strings.HasPrefix(v, "<") && strings.HasSuffix(v, ">")
}

// rowFor is the first choice of the question that stands as the placeholder on the home, on a view the first row of
// the tab the answer names.
func rowFor(q Question, tab string, w Words, placeholder string) (string, bool) {
	options := slices.Clone(q.Options)
	// Take the rows of the tab the answer picks
	for _, t := range q.Tabs {
		// Take the rows of the named tab alone
		if t.Name == tab {
			options = append(options, t.Options...)
		}
	}
	// Take the first row that stands as the placeholder
	for _, o := range options {
		// Take a row whose value stands as the placeholder
		if w.Stand(o.Value) == placeholder {
			return o.Value, true
		}
	}
	return "", false
}

// routedSegment names a pick in the home view by the group it leads into, then the tab and the row of the group's view
// where the pick names one, so the screens past it keep the names they have from the group's own view.
func (w Words) routedSegment(values []string) string {
	a := route(Answers{{Key: "do", Values: values}})
	group := a[0].Values[0]
	// Name a pick that opens the group's own view or question by the group alone
	if len(a) < 2 || a[1].Key != "view" {
		return group
	}
	picked := a[1].Values
	// Name a new order by the tab alone
	if len(picked) > 1 && picked[1] == Order {
		return group + "/" + picked[0] + "/" + Order
	}
	return group + "/" + picked[0] + "/" + strings.Join(w.Abstract(Question{}, picked[1:]), ",")
}
