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
// runs, the options that lead on, and the path of answers from the home view that opens the menu there.
type Node struct {
	Kind     string   `json:"kind"`
	Title    string   `json:"title"`
	Commands []string `json:"commands,omitempty"`
	Options  []Edge   `json:"options"`
	// Path are the answers that open the menu at the screen, or at the question before it that takes typing, each row
	// of the home as its placeholder. The index of paths holds them apart from the map.
	Path menu.Answers `json:"-"`
	// Opens names how the screen opens from its path where it opens elsewhere than at itself: menu.Runs,
	// menu.Typing and menu.Machine.
	Opens string `json:"opens,omitempty"`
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

// Map follows every answer of every screen on a home and draws the screens as nodes, each named by the answers that
// pick its dialog and by its question. Values that come from the home or the user's typing stand as placeholders, so
// screens that differ only by such a value share a node. Every way on carries the keys that take it, where keys
// names them.
func Map(h menu.Home, keys Keys) (map[string]Node, error) {
	words := placeholders(h)
	m := mapper{nodes: map[string]Node{}, words: words, rows: rowWords(words), keys: keys}
	return m.nodes, m.walk(h, nil, nil, 0)
}

// mapper collects the nodes of a home's map and the placeholders that stand for its values.
type mapper struct {
	nodes map[string]Node
	words menu.Words
	// rows are the values that stand for rows of the home, which a path names by placeholder.
	rows menu.Words
	keys Keys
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
	at := m.words.Screen(a, asked, q)
	asked = append(slices.Clone(asked), q)
	n := m.node(at, q, a, asked)
	// Let Esc take a group's first screen back to the home view
	if len(a) == 1 {
		n.add(Edge{Label: "esc", Keys: []string{"ESC"}, Next: menu.MainScreen, Back: true})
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
			edge.Next = m.words.Screen(next, asked, after)
		}
		// Record the keys of a way on the screen lacks so far
		if m.keys != nil && !n.has(edge) {
			pressed, err := m.keys(a, values)
			// Hand back an answer the keys fail to give
			if err != nil {
				return fmt.Errorf("keys for %s on %s: %w", edge.Label, at, err)
			}
			edge.Keys = m.words.Abstract(menu.Question{}, pressed)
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

// node is the node drawn for a screen so far, or a fresh one for the question, opened by the most direct way the walk
// has taken to it.
func (m mapper) node(at string, q menu.Question, a menu.Answers, asked []menu.Question) Node {
	path, opens := m.path(a, asked, len(a)), ""
	// Open a screen past typing at the question that takes it
	if len(path) < len(a) {
		opens = menu.Typing
	}
	n, ok := m.nodes[at]
	// Go on with a node drawn before, opened by this way where it opens there itself or takes fewer answers
	if ok {
		// Take a way that opens at the screen itself over one that opens before typing, then the way of fewer answers
		if (opens == "" && n.Opens == menu.Typing) || (opens == n.Opens && len(path) < len(n.Path)) {
			n.Path, n.Opens = path, opens
		}
		return n
	}
	return Node{Kind: kinds[q.Kind], Title: q.Role, Options: []Edge{}, Path: path, Opens: opens}
}

// path are the first answers up to the end given, cut before the first question that takes typing, with every row of
// the home a choice picks as its placeholder.
func (m mapper) path(a menu.Answers, asked []menu.Question, end int) menu.Answers {
	// Cut the path before the first question that takes typing
	if i := slices.IndexFunc(asked[:end], typing); i >= 0 {
		end = i
	}
	out := make(menu.Answers, end)
	// Name every answer
	for i, x := range a[:end] {
		out[i] = menu.Answer{Key: x.Key, Values: slices.Clone(x.Values)}
		// Keep the values of a question without choices
		if !menu.Choices(asked[i]) {
			continue
		}
		// Name every row by its placeholder
		for j, v := range x.Values {
			out[i].Values[j] = m.rows.Stand(v)
		}
	}
	return out
}

// end draws where a finished dialog goes: a run that leaves output to read shows the done screen, which Enter leaves
// for the view the change came from and Esc for the home view, and any other end goes straight back to that view.
func (m mapper) end(h menu.Home, a menu.Answers, asked []menu.Question, edge Edge) Edge {
	i := origin(a, asked)
	back := m.words.Screen(a[:i], asked[:i], asked[i])
	plan := menu.Plan(h, a)
	// Go straight back where the run leaves nothing to read
	if !leavesOutput(plan) {
		return Edge{Label: edge.Label, Next: back, Back: true}
	}
	edge.Next = m.words.Dialog(a, asked) + "/done"
	n, ok := m.nodes[edge.Next]
	path := m.path(a, asked, len(a)-1)
	// Start the done screen, which opens at the dialog's last question, or open it by this way where it takes fewer
	// answers
	switch {
	case !ok:
		n = Node{Kind: "command", Title: "Done", Options: []Edge{}, Path: path, Opens: menu.Runs}
	case len(path) < len(n.Path):
		n.Path = path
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
	n.add(Edge{Label: "esc", Keys: []string{"ESC"}, Next: menu.MainScreen, Back: true})
	m.nodes[edge.Next] = n
	return edge
}

// origin is where the view a change came from stands among the questions asked: the last view the dialog showed past
// the group's own, and otherwise the group's own screen, or the home view where the dialog began with a pick in it.
func origin(a menu.Answers, asked []menu.Question) int {
	first := 1
	// Go back to the home view where the dialog began with a pick in its tabs
	if len(a) > 0 && len(a[0].Values) > 1 {
		first = 0
	}
	// Look back from the last question for a view
	for i := len(asked) - 1; i > first; i-- {
		// Take the view the change came from
		if asked[i].Kind == menu.View {
			return i
		}
	}
	return first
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
	menu.Select:    "select",
	menu.Multi:     "multi",
	menu.Input:     "input",
	menu.Hidden:    "hidden",
	menu.Confirm:   "confirm",
	menu.View:      "view",
	menu.Checklist: "checklist",
	menu.Review:    "review",
}

// label names an answer abstractly: a row or a typed value by its placeholder's word, an option by its label, and
// a view's key by its help.
func (m mapper) label(q menu.Question, values []string) string {
	abstract := m.words.Abstract(q, values)
	// Name the answer by the kind of question
	switch q.Kind {
	case menu.Input, menu.Hidden:
		return word(abstract[0])
	case menu.Confirm:
		return strings.Join(abstract, ", ")
	case menu.Review:
		return strings.ToLower(q.Action.Verb)
	case menu.Select, menu.Multi, menu.Checklist:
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

// command writes a command line with each value from the home, the user's typing or a choice of ports, time and
// sites as its placeholder, so the lines of one screen differ only where the command takes another form.
func (m mapper) command(c menu.Command, a menu.Answers) string {
	// Name the home a switch opens
	if c.Home != "" {
		return "(home " + c.Home + ")"
	}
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
			words = append(words, menu.Word{Value: value, Word: w}, menu.Word{Value: strings.ReplaceAll(value, " ", ""), Word: w})
		}
	}
	args := make([]string, len(c.Args))
	// Stand every argument, and either side of a setting, for its placeholder
	for i, arg := range c.Args {
		name, value, setting := strings.Cut(arg, "=")
		args[i] = words.Stand(arg)
		// Stand a setting's name and value apart
		if setting && args[i] == arg {
			args[i] = words.Stand(name) + "=" + words.Stand(value)
		}
	}
	return "o3s " + strings.Join(args, " ")
}

// chosen names the placeholder each choice stands as in a command.
var chosen = map[string]string{"ports": "port", "portsTyped": "port", "for": "duration", "forTyped": "duration", "inject": "site"}

// TypedWords names the placeholder each typed question stands as in the map, by the question's key.
var TypedWords = map[string]string{
	"destinations": "destination",
	"file":         "file",
	"forTyped":     "duration",
	"hosts":        "host",
	"jobName":      "job",
	"keyName":      "key",
	"policy":       "policy",
	"portsTyped":   "port",
	"repos":        "repo",
	"secretName":   "secret",
	"store":        "store",
}

// word is a placeholder's word, a plain value as it is.
func word(v string) string {
	return strings.TrimSuffix(strings.TrimPrefix(v, "<"), ">")
}

// placeholders are the values from the user's typing and the home, each with the word that stands for it, the
// longest value first so a value that holds another stands whole.
func placeholders(h menu.Home) menu.Words {
	var out menu.Words
	// Take every typed line by what it holds
	for key, word := range TypedWords {
		lines, _ := Typed(key)
		out = out.With(word, lines...)
	}
	names, _ := Typed("name")
	out = out.With("secret", names...)
	lines, _ := Typed("repos")
	// Take the host every typed repository clones from, which the firewall's line names
	for _, line := range lines {
		// Take the host of a line that reads as a repository
		if r, err := project.Parse(line); err == nil {
			out = out.With("host", r.Host)
		}
	}
	out = out.With("value", fixture.Proposal, fixture.SecretValue)
	out = out.With("host", strings.Fields(fixture.NewHost+" "+fixture.OtherWildcard)...)
	out = out.With("flag", fixture.Toggle)
	out = out.With("choice", fixture.Choice)
	out = out.With("text", fixture.Free)
	out = out.With("value", fixture.ChoiceValue, fixture.OtherChoiceValue, fixture.FloatingTag)
	out = out.With("feature", Tool, Other)
	// Take the home's own values after the typed ones
	for _, x := range menu.HomeWords(h) {
		out = out.With(x.Word, x.Value)
	}
	return out
}

// MarkMachine marks every screen that shows on no home beside a machine home, such as the browser's, as one that
// opens on a machine home alone.
func MarkMachine(states map[string]map[string]Node) {
	beside := map[string]bool{}
	// Take the screens of every home beside a machine home
	for _, h := range Homes() {
		// Take a home whose machine steps a machine home takes
		if !h.Home.OnMachine {
			continue
		}
		// Take every screen of the home
		for id := range states[h.Name] {
			beside[id] = true
		}
	}
	// Mark every screen the homes beside a machine home lack
	for _, nodes := range states {
		// Look at every screen of the state
		for id, n := range nodes {
			// Mark a screen of a machine home alone
			if !beside[id] {
				n.Opens = menu.Machine
				nodes[id] = n
			}
		}
	}
}

// typing reports whether a question takes a line the user types.
func typing(q menu.Question) bool {
	return q.Kind == menu.Input || q.Kind == menu.Hidden
}

// Entry is a way to open the menu at a screen: the path of answers and how the screen opens from it.
type Entry struct {
	Path  menu.Answers `json:"path"`
	Opens string       `json:"opens,omitempty"`
}

// Index lists for every screen of the map each way that opens the menu there, those that pick more of the home's
// rows first, so the home's own rows go before the dialogs that make new ones, and of those the ways of fewer answers
// first, so a screen opens through the view that shows it and not through another group's key.
func Index(states map[string]map[string]Node) map[string][]Entry {
	out := map[string][]Entry{}
	// Take the screens of every home
	for _, nodes := range states {
		// Take every screen's way in
		for id, n := range nodes {
			e := Entry{Path: n.Path, Opens: n.Opens}
			// Keep every way once
			if !slices.ContainsFunc(out[id], func(x Entry) bool { return fmt.Sprint(x) == fmt.Sprint(e) }) {
				out[id] = append(out[id], e)
			}
		}
	}
	// Order every screen's ways
	for _, entries := range out {
		slices.SortFunc(entries, func(a, b Entry) int {
			return cmp.Or(cmp.Compare(rows(b.Path), rows(a.Path)), cmp.Compare(len(a.Path), len(b.Path)),
				cmp.Compare(fmt.Sprint(a), fmt.Sprint(b)))
		})
	}
	return out
}

// rows counts the rows of the home a path picks by placeholder.
func rows(path menu.Answers) int {
	n := 0
	// Count the placeholders of every answer
	for _, x := range path {
		// Count a value that stands as a placeholder
		for _, v := range x.Values {
			// Count a placeholder
			if strings.HasPrefix(v, "<") && strings.HasSuffix(v, ">") {
				n++
			}
		}
	}
	return n
}

// ShownAt names the screen the menu shows after the answers on the home, as the map names it.
func ShownAt(h menu.Home, a menu.Answers) string {
	asked := make([]menu.Question, len(a))
	// Ask every question the answers give
	for i := range a {
		asked[i], _ = menu.Next(h, a[:i])
	}
	q, _ := menu.Next(h, a)
	return placeholders(h).Screen(a, asked, q)
}

// rowKinds are the words that stand for rows of a home, the ones a replay finds among the home's own.
var rowKinds = []string{"feature", "held-secret", "host", "job", "repo", "secret", "store"}

// rowWords are the placeholders that stand for rows of a home.
func rowWords(words menu.Words) menu.Words {
	var out menu.Words
	// Keep every word that stands for a row
	for _, w := range words {
		// Keep a row's word
		if slices.Contains(rowKinds, w.Word) {
			out = append(out, w)
		}
	}
	return out
}

// Rows are the values of every home's rows, which a path names by placeholder alone.
func Rows() []string {
	var out []string
	// Take the rows of every home
	for _, h := range Homes() {
		// Take every value that stands for a row
		for _, w := range rowWords(placeholders(h.Home)) {
			out = append(out, w.Value)
		}
	}
	return out
}
