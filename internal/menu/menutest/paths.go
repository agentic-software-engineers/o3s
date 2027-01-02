package menutest

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/need"
)

// Path is one way through the menu: the questions it asks, the answers it takes, and the commands it ends in. A stuck
// path ends at a question with an empty list of answers.
type Path struct {
	Asked   []menu.Question
	Answers menu.Answers
	Plan    []menu.Command
	Stuck   bool
}

// maxDepth bounds a path, so a menu that keeps asking fails the walk instead of running forever.
const maxDepth = 30

// typed are the lines a test types for each question that takes text, tried in turn until the question's check
// takes one.
var typed = map[string][]string{
	"hosts":      {fixture.NewHost + " " + fixture.OtherWildcard},
	"portsTyped": {strconv.Itoa(fixture.OtherPort) + ", " + strconv.Itoa(fixture.Port)},
	"forTyped":   {fixture.Duration},
	"homeName":   {fixture.HomeName},
	"secretName": {fixture.NewSecret},
	"name":       {fixture.NewSecret},
	"store":      {fixture.AbsentStore},
	"repos":      {fixture.HostedRepo},
	"file":       {fixture.SecretsFile},
	// A key's name and the host it logs in to
	"keyName":      {fixture.Key},
	"destinations": {fixture.SSHHost},
	"jobName":      {fixture.OtherJob},
	"policy":       {policy()},
}

// policy is the policy of job, as one line of JSON without its name.
func policy() string {
	j := job()
	j.Name = ""
	data, _ := json.Marshal(j)
	return string(data)
}

// Walk follows the menu on a home from the home view until it covers every answer of every question at least once,
// full edge coverage. An answer counts once per dialog it is given in, so a path takes an answer already covered
// just where it has to go on.
func Walk(h menu.Home) ([]Path, error) {
	var out []Path
	covered := map[string]bool{}
	var walk func(p Path) error
	walk = func(p Path) error {
		q, done := menu.Next(h, p.Answers)
		// End a path once the menu is done asking
		if done {
			p.Plan = menu.Plan(h, p.Answers)
			out = append(out, p)
			return nil
		}
		// Turn away a menu that keeps asking
		if len(p.Answers) >= maxDepth {
			return fmt.Errorf("the menu asks beyond %d questions after %v", maxDepth, p.Answers)
		}
		answers, err := Answers(q)
		// Hand back a question the walk fails to answer
		if err != nil {
			return err
		}
		p.Asked = append(slices.Clone(p.Asked), q)
		// End a path at a question with an empty list of answers
		if len(answers) == 0 {
			p.Stuck = true
			out = append(out, p)
			return nil
		}
		followed := false
		// Follow every answer the walk has yet to cover
		for _, values := range answers {
			e := edge(p.Answers, q.Key, values)
			// Skip an answer covered already
			if covered[e] {
				continue
			}
			covered[e], followed = true, true
			// Hand back a failure further down
			if err := walk(p.with(q.Key, values)); err != nil {
				return err
			}
		}
		// Go on with the first answer where every answer is covered already
		if !followed {
			return walk(p.with(q.Key, answers[0]))
		}
		return nil
	}
	return out, walk(Path{})
}

// with is the path with one more answer.
func (p Path) with(key string, values []string) Path {
	p.Answers = p.Answers.With(key, values)
	return p
}

// unloaded is a lookup whose catalogs stay on their way for every view, and come in where something waits for one.
type unloaded struct {
	menu.Lookup
}

// Peek reports every catalog as on its way.
func (unloaded) Peek(string) ([]menu.Offer, bool, error) {
	return nil, false, nil
}

// Unloaded is the home with the stores' rows on their way for as long as it is walked, so a walk finds the same paths
// however fast the stores answer.
func Unloaded(h menu.Home) menu.Home {
	h.Lookup = unloaded{h.Lookup}
	return h
}

// Loaded is the path with every view that waited for rows asked again on the home once its stores answered, as the menu
// itself asks it again, so a test marks the rows a user sees. It fails where the home asks nothing at such a view.
func (p Path) Loaded(h menu.Home) (Path, error) {
	p.Asked = slices.Clone(p.Asked)
	// Ask every view that lacks rows again
	for i, q := range p.Asked {
		// Keep a question that holds all of its rows
		if !q.Pending() {
			continue
		}
		// Wait for every store, a store out of reach offering no rows
		for _, s := range h.Stores {
			_, _ = h.Lookup.Catalog(s)
		}
		again, done := menu.Next(h, p.Answers[:i])
		// Turn away a home that asks something else by now
		if done || again.Key != q.Key {
			return p, fmt.Errorf("the menu asks %q in place of %q once the stores answered", again.Key, q.Key)
		}
		p.Asked[i] = again
	}
	return p, nil
}

// edge names an answer within the dialog it is given in: the group, the tab and the row and the action picked before
// it, the question, and the answer, so a row that offers other answers is walked on its own.
func edge(a menu.Answers, key string, values []string) string {
	var dialog []string
	// Name the dialog by the answers that pick it
	for _, x := range a {
		// Take the group, the view's tab and the action
		switch x.Key {
		case "do", "action":
			dialog = append(dialog, x.Key+"="+strings.Join(x.Values, ","))
		case "view":
			dialog = append(dialog, "view="+strings.Join(x.Values[:min(len(x.Values), 2)], ","))
		}
	}
	return strings.Join(dialog, " ") + " | " + key + "=" + strings.Join(values, ",")
}

// Answers are every answer a question takes on the screen, each the values the screen hands back.
func Answers(q menu.Question) ([][]string, error) {
	var out [][]string
	// Answer by the kind of question
	switch q.Kind {
	case menu.Select:
		// Pick every option
		for _, o := range q.Options {
			out = append(out, []string{o.Value})
		}
	case menu.Checklist:
		// Pick every option whose needs the machine meets
		for _, o := range q.Options {
			// Pick an option the machine runs
			if need.Missing(o.Needs) == nil {
				out = append(out, []string{o.Value})
			}
		}
	case menu.Multi:
		all := make([]string, len(q.Options))
		// Mark every option alone, then all of them
		for i, o := range q.Options {
			out, all[i] = append(out, []string{o.Value}), o.Value
		}
		// Mark all of several options
		if len(all) > 1 {
			out = append(out, all)
		}
	case menu.Confirm:
		out = [][]string{{"yes"}, {"no"}}
	case menu.Review:
		out = [][]string{{"yes"}}
		// Type the name back for a removal that asks for it
		if q.Action.Typed != "" {
			out = [][]string{{"yes", q.Action.Typed}}
		}
	case menu.Hidden:
		out = [][]string{{fixture.SecretValue}}
	case menu.Input:
		line, err := typedLine(q)
		// Hand back a question lacking a line to type
		if err != nil {
			return nil, err
		}
		out = [][]string{{line}}
	case menu.View:
		// Answer on every tab
		for _, t := range q.Tabs {
			out = append(out, tabAnswers(t)...)
		}
	}
	return out, nil
}

// Typed are the lines a test types for the question a key names, the first the question's check is meant to take.
func Typed(key string) ([]string, bool) {
	// Type a proposal for a feature's option
	if strings.HasPrefix(key, "option:") {
		return []string{fixture.Proposal}, true
	}
	lines, ok := typed[key]
	return lines, ok
}

// typedLine is the line a test types for a question that takes text, the first its check takes.
func typedLine(q menu.Question) (string, error) {
	lines, ok := Typed(q.Key)
	// Name a question lacking a set line
	if !ok {
		return "", fmt.Errorf("no line to type for %q, add one to menutest's typed lines", q.Key)
	}
	// Take the first line the question's check takes
	for _, line := range lines {
		// Take a line the check takes, or any where the question lacks a check
		if q.Check == nil {
			return line, nil
		}
		// Take a line the check reads
		if _, err := q.Check(line); err == nil {
			return line, nil
		}
	}
	return "", fmt.Errorf("%q's check takes none of %v", q.Key, lines)
}

// tabAnswers are every answer a view's tab takes: each row and key, the marks as they stand, each mark turned, the
// marks cleared, and the first row moved one place down.
func tabAnswers(t menu.Tab) [][]string {
	var out [][]string
	// Act on every key of the tab
	for _, k := range t.Keys {
		out = append(out, []string{t.Name, k.Value})
	}
	// Hand back marks on a tab that takes them
	if t.Multi {
		return append(out, markAnswers(t)...)
	}
	// Pick every row that answers, a row that opens another place of the view staying in it
	for _, o := range t.Options {
		// Pick a row that answers the view
		if o.Opens.Tab == "" {
			out = append(out, []string{t.Name, o.Value})
		}
	}
	// Move the first row one place down on a tab that lets rows move
	if own := t.Own(); t.Reorder && len(own) > 1 {
		order := make([]string, len(own))
		// Take every row's value
		for i, o := range own {
			order[i] = o.Value
		}
		order[0], order[1] = order[1], order[0]
		out = append(out, append([]string{t.Name, menu.Order, order[1]}, order...))
	}
	return out
}

// markAnswers are the marks a tab hands back: as they stand, with each row turned, and cleared, each in the rows'
// order.
func markAnswers(t menu.Tab) [][]string {
	var out [][]string
	marks := func(on func(menu.Option) bool) []string {
		values := []string{t.Name}
		// Take every row marked
		for _, o := range t.Options {
			// Take a marked row
			if on(o) {
				values = append(values, o.Value)
			}
		}
		return values
	}
	marked := func(o menu.Option) bool { return slices.Contains(t.Marked, o.Value) }
	out = append(out, marks(marked))
	// Turn every row's mark alone
	for _, turned := range t.Options {
		out = append(out, marks(func(o menu.Option) bool { return marked(o) != (o.Value == turned.Value) }))
	}
	// Hand back the marks cleared where some stand
	if len(t.Marked) > 0 {
		out = append(out, []string{t.Name})
	}
	return out
}

// Line reads a path the way the trail shows it, then where it ends: the commands it runs, what it notes, an idle
// end, or the question it is stuck at.
func Line(p Path) string {
	var parts []string
	// Show every answer by how it shows, an answer a later one finishes left out for the one that finishes it
	for i, a := range p.Answers {
		// Leave out an answer a later one finishes
		if slices.ContainsFunc(p.Asked[i+1:len(p.Answers)], func(q menu.Question) bool { return q.Completes == a.Key }) {
			continue
		}
		parts = append(parts, Label(p.Asked[i], a.Values))
	}
	return strings.Join(parts, " / ") + " → " + End(p)
}

// End is where a path ends: the commands it runs, what it notes, an idle end, or the question it is stuck at.
func End(p Path) string {
	// Name the question a stuck path ends at
	if p.Stuck {
		return "stuck at " + p.Asked[len(p.Asked)-1].Key
	}
	var ends []string
	// Name every command, note and home switched to
	for _, c := range p.Plan {
		// Name the home the menu switches to
		if c.Home != "" {
			ends = append(ends, "(home "+c.Home+")")
			continue
		}
		// Name a note by its words
		if len(c.Args) == 0 {
			ends = append(ends, "("+c.Note+")")
			continue
		}
		ends = append(ends, "o3s "+strings.Join(c.Args, " ")+marks(c))
	}
	// Name a path with an empty plan
	if len(ends) == 0 {
		return "back"
	}
	return strings.Join(ends, "; ")
}

// marks name how a command runs where it runs apart: quietly, on the real terminal, or restarting the menu.
func marks(c menu.Command) string {
	var out []string
	// Name every way the command runs apart
	for _, m := range []struct {
		on   bool
		name string
	}{{c.Quiet, "quiet"}, {c.Terminal, "terminal"}, {c.Restart, "restart"}} {
		// Name a way that applies
		if m.on {
			out = append(out, m.name)
		}
	}
	// Leave a plain command bare
	if len(out) == 0 {
		return ""
	}
	return " [" + strings.Join(out, ", ") + "]"
}

// Label is how an answer shows: an option by its label, a view's pick by its tab and row, a hidden value hidden, a
// review's action by its verb, and any other value as typed.
func Label(q menu.Question, values []string) string {
	// Show the answer by the kind of question
	switch q.Kind {
	case menu.Select, menu.Multi, menu.Checklist:
		return strings.Join(shown(q.Options, values), ", ")
	case menu.Hidden:
		return "***"
	case menu.Input, menu.Confirm:
		return strings.Join(values, ", ")
	case menu.Review:
		return q.Action.Verb
	case menu.View:
		i := slices.IndexFunc(q.Tabs, func(t menu.Tab) bool { return len(values) > 0 && t.Name == values[0] })
		// Show a pick on a tab the view lacks as typed
		if i < 0 {
			return strings.Join(values, " ")
		}
		t := q.Tabs[i]
		// Show a new order by its rows, keys and marks by their values
		switch {
		case len(values) > 1 && values[1] == menu.Order:
			return t.Name + " order " + strings.Join(shown(t.Options, values[3:]), ", ")
		case t.Multi:
			return t.Name + " [" + strings.Join(shown(t.Options, values[1:]), ", ") + "]"
		}
		return strings.TrimSpace(t.Name + " " + strings.Join(shown(append(slices.Clone(t.Options), keyOptions(t)...), values[1:]), ", "))
	}
	return strings.Join(values, ", ")
}

// keyOptions are a tab's keys as options, each by its help.
func keyOptions(t menu.Tab) []menu.Option {
	out := make([]menu.Option, len(t.Keys))
	// Take every key as an option
	for i, k := range t.Keys {
		out[i] = menu.Option{Value: k.Value, Label: k.Key + " " + k.Help}
	}
	return out
}

// shown are values by their options' labels, a value outside the options as it is.
func shown(options []menu.Option, values []string) []string {
	out := make([]string, len(values))
	// Show every value by its option
	for i, v := range values {
		out[i] = v
		// Take the label of the option the value names
		if j := slices.IndexFunc(options, func(o menu.Option) bool { return o.Value == v }); j >= 0 {
			out[i] = options[j].Shown()
		}
	}
	return out
}
