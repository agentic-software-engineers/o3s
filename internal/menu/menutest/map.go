package menutest

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/project"
)

// Node is one screen of the menu's map: how it takes its answer, the role it plays, the commands a finished dialog
// runs, and the options that lead on.
type Node struct {
	Kind     string   `json:"kind"`
	Title    string   `json:"title"`
	Commands []string `json:"commands,omitempty"`
	Options  []Edge   `json:"options"`
}

// Edge is one way on from a screen: the answer by its abstract label and the screen it leads to, marked where it
// goes back to a screen shown before.
type Edge struct {
	Label string `json:"label"`
	// Keys are the keys that give the answer on the screen, a typed line as its placeholder.
	Keys []string `json:"keys,omitempty"`
	Next string   `json:"next"`
	Back bool     `json:"back,omitempty"`
}

// Keys hands back the keys a user presses to give an answer on the screen the answers before it lead to.
type Keys func(a menu.Answers, values []string) ([]string, error)

// Main names the main menu in the map.
const Main = "main"

// Map follows every answer of every screen on a home and draws the screens as nodes, each named by the answers that
// pick its dialog and by its question. Values that come from the home or the user's typing stand as placeholders, so
// screens that differ only by such a value share a node. Every way on carries the keys that take it, where keys
// names them.
func Map(h menu.Home, keys Keys) (map[string]Node, error) {
	m := mapper{nodes: map[string]Node{}, words: placeholders(h), keys: keys}
	return m.nodes, m.walk(h, nil, nil, 0)
}

// mapper collects the nodes of a home's map and the placeholders that stand for its values.
type mapper struct {
	nodes map[string]Node
	words []placeholder
	keys  Keys
}

// placeholder is a value from the home or the user's typing and the word that stands for it.
type placeholder struct {
	value, word string
}

// walk draws the screen the answers lead to and follows each of its answers.
func (m mapper) walk(h menu.Home, a menu.Answers, asked []menu.Question, depth int) error {
	// Turn away a menu that keeps asking
	if depth > maxDepth {
		return fmt.Errorf("the menu asks beyond %d questions after %v", maxDepth, a)
	}
	q, done := menu.Next(h, a)
	// Leave a finished dialog to the end its last answer drew
	if done {
		return nil
	}
	answers, err := Answers(q)
	// Hand back a question the walk fails to answer
	if err != nil {
		return err
	}
	at := m.id(a, asked, q)
	asked = append(slices.Clone(asked), q)
	n := m.node(at, q)
	// Let Esc take a group's first screen back to the main menu
	if len(a) == 1 {
		n.add(Edge{Label: "esc", Keys: []string{"ESC"}, Next: Main, Back: true})
	}
	// Follow every answer the screen takes
	for _, values := range answers {
		next := a.With(q.Key, values)
		after, finished := menu.Next(h, next)
		edge := Edge{Label: m.label(q, values)}
		// Lead to the next screen, or draw where a finished dialog goes
		if finished {
			edge = m.end(h, next, asked, edge)
		} else {
			edge.Next = m.id(next, asked, after)
		}
		// Record the keys of a way on the screen lacks so far
		if m.keys != nil && !n.has(edge) {
			pressed, err := m.keys(a, values)
			// Hand back an answer the keys fail to give
			if err != nil {
				return fmt.Errorf("keys for %s on %s: %w", edge.Label, at, err)
			}
			edge.Keys = m.abstract(menu.Question{}, pressed)
		}
		n.add(edge)
		m.nodes[at] = n
		// Follow a dialog that goes on asking
		if err := m.walk(h, next, asked, depth+1); err != nil {
			return err
		}
		n = m.nodes[at]
	}
	m.nodes[at] = n
	return nil
}

// node is the node drawn for a screen so far, or a fresh one for the question.
func (m mapper) node(at string, q menu.Question) Node {
	// Go on with a node drawn before
	if n, ok := m.nodes[at]; ok {
		return n
	}
	return Node{Kind: kinds[q.Kind], Title: q.Role, Options: []Edge{}}
}

// end draws where a finished dialog goes: a run that leaves output to read shows the done screen, which Enter leaves
// for the view the change came from and Esc for the main menu, and any other end goes straight back to that view.
func (m mapper) end(h menu.Home, a menu.Answers, asked []menu.Question, edge Edge) Edge {
	i := origin(asked)
	back := m.id(a[:i], asked[:i], asked[i])
	plan := menu.Plan(h, a)
	// Go straight back where the run leaves nothing to read
	if !leavesOutput(plan) {
		return Edge{Label: edge.Label, Next: back, Back: true}
	}
	edge.Next = m.dialog(a, asked) + "/done"
	n, ok := m.nodes[edge.Next]
	// Start the done screen
	if !ok {
		n = Node{Kind: "command", Title: "Done", Options: []Edge{}}
	}
	// Name every command the run takes, each once
	for _, c := range plan {
		line := m.command(c, a)
		// Add a command the node lacks
		if !slices.Contains(n.Commands, line) {
			n.Commands = append(n.Commands, line)
		}
	}
	n.add(Edge{Label: "enter", Keys: []string{"ENTER"}, Next: back, Back: true})
	n.add(Edge{Label: "esc", Keys: []string{"ESC"}, Next: Main, Back: true})
	m.nodes[edge.Next] = n
	return edge
}

// origin is where the view a change came from stands among the questions asked: the last view the dialog showed past
// the group's own, and the group's own screen otherwise.
func origin(asked []menu.Question) int {
	// Look back from the last question for a view
	for i := len(asked) - 1; i > 1; i-- {
		// Take the view the change came from
		if asked[i].Kind == menu.View {
			return i
		}
	}
	return 1
}

// leavesOutput reports whether a run leaves something on the screen to read: a note, or a command that runs neither
// quietly nor on the real terminal, and none that replaces the binary.
func leavesOutput(plan []menu.Command) bool {
	// A new binary takes over at the group's view
	if slices.ContainsFunc(plan, func(c menu.Command) bool { return c.Restart }) {
		return false
	}
	return slices.ContainsFunc(plan, func(c menu.Command) bool { return !c.Quiet && !c.Terminal })
}

// add adds an edge the node lacks.
func (n *Node) add(e Edge) {
	// Keep an edge once
	if !n.has(e) {
		n.Options = append(n.Options, e)
	}
}

// has reports whether the node leads on by the edge's label to the edge's screen already.
func (n *Node) has(e Edge) bool {
	return slices.ContainsFunc(n.Options, func(o Edge) bool { return o.Label == e.Label && o.Next == e.Next && o.Back == e.Back })
}

// kinds name every kind of question in the map.
var kinds = map[menu.Kind]string{
	menu.Select:  "select",
	menu.Multi:   "multi",
	menu.Input:   "input",
	menu.Hidden:  "hidden",
	menu.Confirm: "confirm",
	menu.View:    "view",
}

// id names the screen a question shows: the main menu for the first, and otherwise the answers that picked its
// dialog joined by slashes, followed by the question's key where the question is the dialog's own step. A value from
// the home or the user's typing stands as its placeholder, so the same screen keeps its name in every home.
func (m mapper) id(a menu.Answers, asked []menu.Question, q menu.Question) string {
	// Name the main menu
	if len(a) == 0 {
		return Main
	}
	at := m.dialog(a, asked)
	// Name a screen that picks a dialog by the dialog alone
	if picks(q) {
		return at
	}
	name, of, ok := strings.Cut(q.Key, ":")
	// Name a key that holds a value by its placeholder
	if ok {
		return at + "/" + name + ":" + stand(m.words, of)
	}
	return at + "/" + q.Key
}

// dialog names the dialog the answers lead into by every answer that picked it.
func (m mapper) dialog(a menu.Answers, asked []menu.Question) string {
	var parts []string
	// Take every answer that picked a dialog
	for i, x := range a {
		// Name the answer of a picking question
		if picks(asked[i]) {
			parts = append(parts, m.segment(asked[i], x.Values))
		}
	}
	return strings.Join(parts, "/")
}

// picks reports whether a question picks the dialog that follows: the main menu, a view and a detail's actions.
func picks(q menu.Question) bool {
	return q.Key == "do" || q.Key == "action" || q.Kind == menu.View
}

// segment names a picking answer in a screen's name: a view's pick by its tab and row, its marks and a new order by
// the tab alone, and a choice by its value.
func (m mapper) segment(q menu.Question, values []string) string {
	abstract := m.abstract(q, values)
	// Name a view's pick
	if q.Kind == menu.View {
		t := q.Tabs[slices.IndexFunc(q.Tabs, func(t menu.Tab) bool { return t.Name == values[0] })]
		// Name marks, a new order and a pick of a row or a key
		switch {
		case t.Multi:
			return t.Name + "/" + cmp.Or(strings.Join(abstract[1:], ","), "none")
		case len(values) > 1 && values[1] == menu.Order:
			return t.Name + "/" + menu.Order
		case len(values) < 2:
			return t.Name
		}
		return t.Name + "/" + strings.Join(abstract[1:], ",")
	}
	return strings.Join(abstract, ",")
}

// label names an answer abstractly: a row or a typed value by its placeholder's word, an option by its label, and
// a view's key by its help.
func (m mapper) label(q menu.Question, values []string) string {
	abstract := m.abstract(q, values)
	// Name the answer by the kind of question
	switch q.Kind {
	case menu.Input, menu.Hidden:
		return word(abstract[0])
	case menu.Confirm:
		return strings.Join(abstract, ", ")
	case menu.Select, menu.Multi:
		return strings.Join(m.shown(q.Options, values, abstract), ", ")
	case menu.View:
		t := q.Tabs[slices.IndexFunc(q.Tabs, func(t menu.Tab) bool { return t.Name == values[0] })]
		// Name a new order, marks and a single pick
		switch {
		case len(values) > 1 && values[1] == menu.Order:
			return "order"
		case t.Multi:
			return "marks: " + cmp.Or(strings.Join(m.shown(t.Options, values[1:], abstract[1:]), ", "), "none")
		case len(values) < 2:
			return t.Name
		}
		return strings.Join(m.shown(append(slices.Clone(t.Options), keyOptions(t)...), values[1:], abstract[1:]), ", ")
	}
	return strings.Join(abstract, ", ")
}

// shown names values by their options' labels, a value that stands as a placeholder by its word.
func (m mapper) shown(options []menu.Option, values, abstract []string) []string {
	labels := shown(options, values)
	// Name a placeholder by its word
	for i, v := range abstract {
		// Take the word of a placeholder
		if v != values[i] {
			labels[i] = word(v)
		}
	}
	return labels
}

// abstract hands back the values with each one from the home or the user's typing as its placeholder.
func (m mapper) abstract(q menu.Question, values []string) []string {
	// Stand a hidden line for its value
	if q.Kind == menu.Hidden {
		return []string{"<value>"}
	}
	out := make([]string, len(values))
	// Stand every value for its placeholder
	for i, v := range values {
		out[i] = stand(m.words, v)
	}
	return out
}

// command writes a command line with each value from the home, the user's typing or a choice of ports, time and
// sites as its placeholder, so the lines of one screen differ only where the command takes another form.
func (m mapper) command(c menu.Command, a menu.Answers) string {
	// Name a note by its words
	if len(c.Args) == 0 {
		return "(" + c.Note + ")"
	}
	words := slices.Clone(m.words)
	// Take the choices the answers made
	for _, x := range a {
		// Take a choice that stands for a value
		if w, ok := chosen[x.Key]; ok {
			value := strings.Join(x.Values, ",")
			words = append(words, placeholder{value, w}, placeholder{strings.ReplaceAll(value, " ", ""), w})
		}
	}
	args := make([]string, len(c.Args))
	// Stand every argument, and either side of a setting, for its placeholder
	for i, arg := range c.Args {
		name, value, setting := strings.Cut(arg, "=")
		args[i] = stand(words, arg)
		// Stand a setting's name and value apart
		if setting && args[i] == arg {
			args[i] = stand(words, name) + "=" + stand(words, value)
		}
	}
	return "o3s " + strings.Join(args, " ")
}

// chosen names the placeholder each choice stands as in a command.
var chosen = map[string]string{"ports": "port", "portsTyped": "port", "for": "duration", "forTyped": "duration", "inject": "site"}

// stand hands back the placeholder a value stands as, a value without one as it is.
func stand(words []placeholder, v string) string {
	// Take the placeholder that matches the value
	if j := slices.IndexFunc(words, func(p placeholder) bool { return p.value == v }); j >= 0 {
		return "<" + words[j].word + ">"
	}
	return v
}

// word is a placeholder's word, a plain value as it is.
func word(v string) string {
	return strings.TrimSuffix(strings.TrimPrefix(v, "<"), ">")
}

// placeholders are the values from the home and the user's typing, each with the word that stands for it, the
// longest value first so a value that holds another stands whole.
func placeholders(h menu.Home) []placeholder {
	var out []placeholder
	add := func(word string, values ...string) {
		// Take every value once
		for _, v := range values {
			// Skip an empty value and one taken already
			if v != "" && !slices.ContainsFunc(out, func(p placeholder) bool { return p.value == v }) {
				out = append(out, placeholder{v, word})
			}
		}
	}
	// Take every typed line by what it holds
	for key, word := range map[string]string{"hosts": "host", "portsTyped": "port", "forTyped": "duration", "secretName": "secret", "name": "secret", "store": "store", "repos": "repo", "typed": "name"} {
		lines, _ := Typed(key)
		add(word, lines...)
	}
	// Take the host every typed repository clones from, which the firewall's line names
	for _, key := range []string{"repos", "typed"} {
		lines, _ := Typed(key)
		// Look at every typed line
		for _, line := range lines {
			// Take the host of a line that reads as a repository
			if r, err := project.Parse(line); err == nil {
				add("host", r.Host)
			}
		}
	}
	add("value", fixture.Proposal, fixture.SecretValue)
	add("host", strings.Fields(fixture.NewHost+" "+fixture.OtherWildcard)...)
	add("flag", fixture.Toggle)
	add("choice", fixture.Choice)
	add("text", fixture.Free)
	add("value", fixture.ChoiceValue, fixture.OtherChoiceValue, fixture.FloatingTag)
	add("feature", Tool, Other)
	// Take the home's own values
	for _, host := range h.Hosts {
		add("host", host.Name)
	}
	// Take every secret the home knows, one that holds a value apart, as its detail offers other actions
	for _, s := range h.Secrets {
		add(map[bool]string{false: "secret", true: "held-secret"}[s.Set], s.Name)
	}
	// Take every feature installed
	for _, f := range h.Installed {
		add("feature", f.Package)
	}
	// Take every store and the features it offers
	for _, s := range h.Stores {
		add("store", s)
		offers, _, _ := h.Lookup.Peek(s)
		// Take every feature the store offers, by its package and by its id
		for _, o := range offers {
			add("feature", s+"/"+o.ID, o.ID)
		}
	}
	// Take every project
	for _, p := range h.Projects {
		add("repo", p)
	}
	slices.SortStableFunc(out, func(a, b placeholder) int { return cmp.Compare(len(b.value), len(a.value)) })
	return out
}
