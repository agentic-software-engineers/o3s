package tui

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/menu/menutest"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/tui/screentest"
)

// instant are the commands that run at once, each because undoing it is as quick as doing it, or because it leaves
// the home as it is.
var instant = map[string]string{
	"cage ide":      "opens an editor, changing nothing",
	"cage logs":     "collects the logs into a new folder, reading alone",
	"cage shell":    "opens a shell, changing nothing",
	"feature order": "moving the row back undoes it",
	"init --yes":    "finishes the VM the user started",
}

// knownBreaks are the breaks of the rules the menu shows today, each named by the finding a fix removes it with.
// Fixing one removes its entry, and a new break fails the test.
var knownBreaks = map[string]string{}

// rule is one rule of a screen's anatomy: what it checks on a screen, and why it waits while it is switched off.
type rule struct {
	name  string
	check func(m model, p page, lines []string) []string
	// off says why the rule waits, and stays empty for a rule switched on.
	off string
}

// anatomy are the rules of a screen's anatomy top to bottom, each switched on by an empty reason to wait.
var anatomy = []rule{
	{name: "header", check: headerBreaks, off: "the trail shows a hidden value as ***"},
	{name: "trail", check: trailBreaks},
	{name: "title", check: titleBreaks},
	{name: "description", check: descriptionBreaks, off: "questions still say what happens in a summary, a detail line or not at all"},
	{name: "content", check: contentBreaks},
	{name: "state", check: stateBreaks},
	{name: "review", check: reviewBreaks},
	{name: "room", check: roomBreaks},
	{name: "paging", check: pagingBreaks},
	{name: "key hints", check: hintBreaks},
}

// hintLabels are the one label each shared key carries, Esc's on the screen the menu opened at and Enter's on a text
// field apart.
var hintLabels = map[string]string{"↑/↓": "move", "enter": "select", "esc": "back", "/": "search"}

// numberedRow is a row a digit picks.
var numberedRow = regexp.MustCompile(`^(❯ |  )[1-9]\. `)

// stateMark is a state's symbol standing apart, with the word after it, a state of several words read whole.
var stateMark = regexp.MustCompile(`(?:^|\s)([✓✗●!?])(?: (` + stateWords() + `))?`)

// stateWords matches the word a state goes by, the states of several words first and longest first, so each reads
// whole.
func stateWords() string {
	var several []string
	// Take every state of several words
	for _, w := range status.All {
		// Take a state whose word holds a space
		if strings.Contains(string(w), " ") {
			several = append(several, regexp.QuoteMeta(string(w)))
		}
	}
	slices.SortFunc(several, func(a, b string) int { return len(b) - len(a) })
	return strings.Join(append(several, `\S+`), "|")
}

// stateStandIn is a word or a dash that stands in for a state or for none.
var stateStandIn = regexp.MustCompile(`(?i)\bempty\b|(?:^|\s)–(?:\s|$)`)

// asked reports whether the screen asks a question.
func asked(m model) bool {
	return m.state == asking
}

// opening reports whether the screen is the one the menu opened at.
func opening(m model) bool {
	return asked(m) && len(m.answers) <= len(m.cfg.Start)
}

// hintBlock are the lines the key hints take at the bottom of a screen, below the last empty line.
func hintBlock(lines []string) []string {
	start := len(lines)
	// Take the lines up from the bottom to the gap above the hints
	for start > 0 && lines[start-1] != "" {
		start--
	}
	return lines[start:]
}

// hints are the keys the lines at the bottom of a screen name, each with its label, a key cut at the edge left out.
func hints(lines []string) [][2]string {
	var out [][2]string
	// Take every key the lines name
	for part := range strings.SplitSeq(strings.Join(hintBlock(lines), " · "), " · ") {
		k, label, found := strings.Cut(part, " ")
		// Leave out a key cut at the edge
		if !found || strings.HasSuffix(part, "…") {
			continue
		}
		out = append(out, [2]string{k, label})
	}
	return out
}

// headerBreaks are the header's breaks: a trail that starts elsewhere than home, or shows a raw value.
func headerBreaks(m model, _ page, _ []string) []string {
	crumbs := m.crumbs()
	// Note a trail that starts elsewhere than home
	if !strings.HasPrefix(stripped(m.trail()), home) {
		return []string{"trail starts elsewhere than home"}
	}
	// Note a trail that shows a hidden value as it is kept
	if slices.Contains(crumbs, "***") {
		return []string{"trail shows a raw value"}
	}
	return nil
}

// trailBreaks are the trail's breaks: a name the user just gave that the trail leaves out on the screen after it.
// Every screen of a walk checks the answer just before it, so each name is checked where it first joins the trail.
func trailBreaks(m model, _ page, _ []string) []string {
	// Look at a dialog with an answer given
	if len(m.answers) == 0 {
		return nil
	}
	last := m.answers[len(m.answers)-1]
	q, _ := menu.Next(m.home, m.answers[:len(m.answers)-1])
	// Note a name the user just gave that the trail leaves out
	if q.Names && q.Key == last.Key && !slices.Contains(m.crumbs(), crumb(q, last.Values)) {
		return []string{"trail lacks the name: " + q.Role}
	}
	return nil
}

// titleBreaks are the title's breaks: a question without a title that asks, named by the part the screen plays.
func titleBreaks(m model, p page, _ []string) []string {
	// Note a question whose title asks nothing
	if asked(m) && !strings.HasSuffix(p.title, "?") {
		return []string{"title asks nothing: " + m.q.Role}
	}
	return nil
}

// titled keeps the title a question screen shows on its page under the part it plays, leaving out the review, whose
// title names the change it takes.
func titled(titles map[string]map[string]bool, m model, p page) {
	// Keep the title of a question other than the review
	if asked(m) && m.q.Kind != menu.Review {
		// Start the titles of a part seen the first time
		if titles[m.q.Role] == nil {
			titles[m.q.Role] = map[string]bool{}
		}
		titles[m.q.Role][p.title] = true
	}
}

// descriptionBreaks are the description's breaks: a question without one sentence that says what happens.
func descriptionBreaks(m model, p page, _ []string) []string {
	d := p.description
	// Note a question whose description is other than one sentence
	if asked(m) && (!strings.HasSuffix(d, ".") || strings.Contains(strings.TrimSuffix(d, "."), ". ")) {
		return []string{"description other than one sentence"}
	}
	return nil
}

// contentBreaks are a list's breaks: words beside an option past its label, badge, tag and columns, a state cut at the
// edge, and the detail of the highlighted option anywhere but directly under its row, where the list keeps it in its
// room.
func contentBreaks(m model, _ page, lines []string) []string {
	l, isList := listed(m)
	// Leave out every screen but a list
	if !asked(m) || !isList {
		return nil
	}
	var out []string
	trail := strings.Join(m.crumbs(), " / ")
	current, highlighted := l.highlighted()
	rows := rowTexts(lines)
	// Check the row of every option in view
	for _, o := range l.shown() {
		at := rowOf(rows, o)
		// Leave out an option outside the window
		if at < 0 {
			continue
		}
		// Note words beside the option
		if aside := beside(rows[at], o); aside != "" {
			out = append(out, "side note "+aside+": "+trail)
		}
		// Note a state the row cuts at the edge
		for _, c := range o.Columns {
			// Require a cell with a state whole on its row
			if c.State != "" && !strings.Contains(rows[at], stripped(cellView(c))) {
				out = append(out, "state cut: "+trail)
			}
		}
		// Note a highlighted option whose detail shows elsewhere than directly under its row, which a list that fills
		// its room leaves out first
		if highlighted && o.Value == current.Value && o.Detail != "" && !under(lines, at, o.Detail) && !dropped(m, lines, o.Detail) {
			out = append(out, "detail away from its row: "+trail)
		}
	}
	return out
}

// dropped reports whether a list left a detail out for room: the detail shows nowhere and the field fills its room.
func dropped(m model, lines []string, detail string) bool {
	return !slices.ContainsFunc(lines, func(l string) bool { return strings.TrimSpace(l) == detail }) && full(m)
}

// full reports whether the field takes every line of its room.
func full(m model) bool {
	return strings.Count(m.laidOut().field, "\n")+1 >= m.fieldRoom()
}

// listed is the list a screen picks from, and whether it shows one.
func listed(m model) (list, bool) {
	// Take the list of each kind of field that holds one
	switch f := m.field.(type) {
	case choice:
		return f.list, true
	case multi:
		return f.list, true
	case view:
		_, l := f.current()
		return *l, true
	case checklist:
		return f.list, true
	}
	return list{}, false
}

// rowLead is what a row starts with before its label: the pointer or its room, a number, and a mark.
var rowLead = regexp.MustCompile(`^(?:❯ |↕ |  )(?:[1-9]\. )?(?:\[[ x]\] )?`)

// rowTexts are the lines past the lead a row starts with, and empty for a line without one.
func rowTexts(lines []string) []string {
	out := make([]string, len(lines))
	// Take every line past its lead
	for i, l := range lines {
		// Keep the text of a line a row may stand on
		if lead := rowLead.FindString(l); lead != "" {
			out[i] = l[len(lead):]
		}
	}
	return out
}

// rowOf is the line an option's row stands on, the last one that starts with its whole label, and -1 where none does.
func rowOf(rows []string, o menu.Option) int {
	label := o.Shown()
	// Look from the bottom, where the list stands below the lines above it
	for i, r := range slices.Backward(rows) {
		rest, found := strings.CutPrefix(r, label)
		// Take the line that starts with the whole label
		if found && (rest == "" || strings.HasPrefix(rest, "  ") || strings.HasPrefix(rest, "…")) {
			return i
		}
	}
	return -1
}

// beside is what a row shows past its label, badge, tag and columns, and empty for a row cut at the edge.
func beside(row string, o menu.Option) string {
	// Leave out a row cut at the edge, whose last words are gone
	if strings.HasSuffix(row, "…") {
		return ""
	}
	parts := []string{o.Shown(), o.Badge, o.Tag}
	// Take the drawn value of every column
	for _, c := range o.Columns {
		parts = append(parts, stripped(cellView(c)))
	}
	// Take every part the row draws out of it, whole or shortened
	for _, p := range parts {
		// Leave out an absent part
		if strings.TrimSpace(p) != "" {
			row = strings.Replace(row, drawnAs(row, p), "", 1)
		}
	}
	return strings.TrimSpace(row)
}

// drawnAs is how a row draws a part: whole, or its longest start the row shows ending in an ellipsis.
func drawnAs(row, part string) string {
	r := []rune(part)
	// Try the part whole, then ever shorter starts of it
	for n := len(r); n > 0; n-- {
		shown := string(r[:n])
		// Mark a start shorter than the part as cut
		if n < len(r) {
			shown += "…"
		}
		// Take the first form the row holds
		if strings.Contains(row, shown) {
			return shown
		}
	}
	return part
}

// under reports whether the line below a row is the detail, indented past the pointer and cut at the edge where it
// runs long.
func under(lines []string, at int, detail string) bool {
	// Report a row on the last line
	if at+1 >= len(lines) || !strings.HasPrefix(lines[at+1], "    ") {
		return false
	}
	shown := strings.TrimSpace(lines[at+1])
	return shown == detail || strings.HasSuffix(shown, "…") && strings.HasPrefix(detail, strings.TrimSuffix(shown, "…"))
}

// stateBreaks are the state's breaks: a symbol without the one word its state goes by, a word or a dash in place of
// a state or of none, a blank cell, a state's word drawn as plain text, and a raw warning on a done screen the menu
// draws itself.
func stateBreaks(m model, _ page, lines []string) []string {
	var out []string
	trail := strings.Join(m.crumbs(), " / ")
	drawn := m.state == done && m.progress != nil && !m.progress.failed
	// Look at every line for a symbol, a stand-in and a raw warning
	for _, l := range lines {
		// Note a raw warning on a screen whose states the menu draws
		if drawn && strings.HasPrefix(strings.TrimSpace(l), "warning:") {
			out = append(out, "warning without its state: "+trail)
		}
		// Note a symbol followed by other than the word of a state it marks
		for _, mark := range stateMark.FindAllStringSubmatch(l, -1) {
			// Leave out a word cut at the edge
			if strings.HasSuffix(l, "…") && (mark[2] == "" || strings.HasSuffix(mark[2], "…")) {
				continue
			}
			// Note a symbol that marks no state by that word, a text field's check by its field
			if _, isText := m.field.(text); looks[status.Word(mark[2])].symbol != mark[1] && asked(m) && isText {
				out = append(out, mark[1]+" without its word: a text field's check")
			} else if looks[status.Word(mark[2])].symbol != mark[1] {
				out = append(out, mark[1]+" without its word: "+trail)
			}
		}
		// Note a word or a dash in place of a state or of none
		if stand := stateStandIn.FindString(l); stand != "" {
			out = append(out, strings.TrimSpace(stand)+" in place of a word: "+trail)
		}
	}
	// Check every cell a question draws
	for _, c := range cells(m) {
		// Note a blank cell
		if c == (menu.Cell{}) {
			out = append(out, "blank in place of none: "+trail)
		}
		// Note a state's word drawn as plain text
		if slices.Contains(status.All, status.Word(c.Value)) {
			out = append(out, c.Value+" as plain text: "+trail)
		}
	}
	return out
}

// cells are the cells a question draws: every column of every option, the question's and its tabs', and every fact.
func cells(m model) []menu.Cell {
	var out []menu.Cell
	// Take no cells from a screen that asks nothing
	if !asked(m) {
		return nil
	}
	options := slices.Clone(m.q.Options)
	// Take the options of every tab
	for _, t := range m.q.Tabs {
		options = append(options, t.Options...)
	}
	// Take every column of every option
	for _, o := range options {
		out = append(out, o.Columns...)
	}
	// Take every fact
	for _, f := range m.q.Facts {
		out = append(out, f.Cell())
	}
	return out
}

// reviewHints are the hints of a review: moving where a row edits, Enter editing such a row, the key that takes the
// action named by its verb, and Esc.
var reviewHints = regexp.MustCompile(`^(↑/↓ move · )?(enter edit · )?(\S+) ([a-z]+) · esc (back|quit)$`)

// escOnly are the hints of a review that waits for the name typed back: Esc alone.
var escOnly = regexp.MustCompile(`^esc (back|quit)$`)

// reviewBreaks are the review's breaks: a change that asks Apply? or a typed confirm in place of the shared review, a
// removal with a row the user edits, and a review whose hints name other keys than moving, editing, its action by its
// verb, and Esc.
func reviewBreaks(m model, p page, lines []string) []string {
	// Look at a screen that asks
	if !asked(m) {
		return nil
	}
	// Note a change that ends on a confirm of its own
	if t := p.title; t == "Apply?" || strings.Contains(t, "to confirm") {
		return []string{"confirm in place of the review"}
	}
	// Look at the hints of a review
	if m.q.Kind != menu.Review {
		return nil
	}
	// Note a removal with a row the user edits, since a removal shows what goes as it stands
	if m.q.Action.Verb == "Remove" && slices.ContainsFunc(m.q.Rows, func(r menu.Row) bool { return r.Edit != "" }) {
		return []string{"removal edits a row: " + strings.Join(m.crumbs(), " / ")}
	}
	r, _ := m.field.(review)
	shown := strings.Join(hintBlock(lines), " · ")
	// Note a removal that names a key beside Esc while the name typed back differs
	if r.typing() && !r.matches() {
		// Take only Esc while Enter takes nothing
		if !escOnly.MatchString(shown) {
			return []string{"review hints: " + shown}
		}
		return nil
	}
	got := reviewHints.FindStringSubmatch(shown)
	verb := strings.ToLower(m.q.Action.Verb)
	takes := verb[:1]
	// Take the action on Enter where the name is typed back
	if m.q.Action.Typed != "" {
		takes = "enter"
	}
	// Note hints other than a review's, or an action named other than by its verb
	if got == nil || got[3] != takes || got[4] != verb {
		return []string{"review hints: " + shown}
	}
	return nil
}

// pagingKeys are the keys that page through a run's output, each with the key presses it takes.
var pagingKeys = []struct {
	binding key.Binding
	presses []tea.KeyPressMsg
}{
	{binding: keyMove, presses: []tea.KeyPressMsg{{Code: tea.KeyUp}, {Code: tea.KeyDown}}},
	{binding: keyPage, presses: []tea.KeyPressMsg{{Code: tea.KeyPgUp}, {Code: tea.KeyPgDown}}},
}

// pagingBreaks are the paging keys' breaks on the screen of a run: a key the hints name that leaves the screen as it
// is, and a key that pages the screen while the hints leave it out, so the hints name the paging keys exactly where
// the output on the screen pages.
func pagingBreaks(m model, _ page, lines []string) []string {
	// Check the screens of a run, a question naming the keys of its own field
	if m.state != running && m.state != done {
		return nil
	}
	var out []string
	// Check every paging key against what it does to the screen
	for _, p := range pagingKeys {
		k := p.binding
		named := slices.Contains(hints(lines), [2]string{k.Help().Key, k.Help().Desc})
		pages := slices.ContainsFunc(p.presses, func(press tea.KeyPressMsg) bool {
			next, _ := m.Update(press)
			return !slices.Equal(screen(next.(model)), lines)
		})
		// Note a key named without paging, and one that pages unnamed
		if named != pages {
			out = append(out, fmt.Sprintf("%s named %t, pages %t: %s", k.Help().Key, named, pages, strings.Join(m.crumbs(), " / ")))
		}
	}
	return out
}

// roomBreaks are the content's breaks of the room the frame counts for the keys the screen shows, so the content and
// the hints share the terminal's height without either losing a line.
func roomBreaks(m model, p page, _ []string) []string {
	room := m.frame().room(p, p.keys)
	// Note content that runs past the room
	if shown := strings.Count(strings.Join(p.content, "\n"), "\n") + 1; shown > room {
		return []string{fmt.Sprintf("room: %d lines in a room of %d", shown, room)}
	}
	return nil
}

// hintBreaks are the key hints' breaks: hints off the terminal's last line, a shared key under another label, and the
// digits beside a list without numbers. A label names the key alone, so a break shows once wherever it shows.
func hintBreaks(m model, _ page, lines []string) []string {
	var out []string
	// Note hints off the last line, where the terminal's height is known
	if len(lines) != m.height || len(hints(lines)) == 0 {
		out = append(out, "off the last line: "+strings.Join(m.crumbs(), " / "))
	}
	// Note a hint line cut at the edge among other hints, which leaves the keys past it out, a single hint wider
	// than the screen on a line of its own aside
	if slices.ContainsFunc(hintBlock(lines), func(l string) bool { return strings.HasSuffix(l, "…") && strings.Contains(l, " · ") }) {
		out = append(out, "cut: "+strings.Join(m.crumbs(), " / "))
	}
	// Note a done screen that offers a next step without naming Enter as opening it
	if m.offersNext() && !slices.Contains(hints(lines), [2]string{"enter", "open"}) {
		out = append(out, "next step without enter open")
	}
	// Check every key the hints name
	for _, h := range hints(lines) {
		want, shared := hintLabels[h[0]]
		// Name Enter as confirming the line a text field takes
		if _, isText := m.field.(text); asked(m) && isText && h[0] == "enter" {
			want = "confirm"
		}
		// Name Enter as editing the row of a review, or as its verb where the name is typed back
		if r, isReview := m.field.(review); asked(m) && isReview && h[0] == "enter" {
			want = "edit"
			// Take the verb where the name is typed back
			if r.q.Action.Typed != "" {
				want = strings.ToLower(r.q.Action.Verb)
			}
		}
		// Name Enter as opening the next step a done screen offers
		if m.offersNext() && h[0] == "enter" {
			want = "open"
		}
		// Name Esc as leaving on the screen the menu opened at
		if h[0] == "esc" && opening(m) && h[1] == "quit" {
			continue
		}
		// Note a shared key under another label
		if shared && h[1] != want {
			out = append(out, h[0]+" "+h[1])
		}
		// Note digits beside a list a digit picks nothing in
		if strings.HasPrefix(h[0], "1-") && !slices.ContainsFunc(lines, numberedRow.MatchString) {
			out = append(out, "digits without numbers: "+strings.Join(m.crumbs(), " / "))
		}
	}
	return out
}

// ruleSizes are the sizes the rules hold at: the usual terminal, a wider one, a small one with the two-line header, and
// a short one.
var ruleSizes = [][2]int{{usualWidth, usualHeight}, {100, 24}, {60, 16}, {usualWidth, 14}}

// docsSizes are the sizes the screens of the docs hold the rules at: a wide terminal and a small one with the
// two-line header.
var docsSizes = [][2]int{{100, 24}, {60, 16}}

// breaks are every break of the rules on the screens of every path of every home, the screens paths end at, the
// loading, running and failed screens beside them, and the seeded walks from them included, on every screen of the
// docs, and in the plans, at the sizes the menu runs at, with every key under each label the screens name it by. The
// walks run beside each other, one subtest per path and size, each screen checked by the first path that reaches it,
// and a seeded walk that meets a break outside the known ones stops with the keys that led to it.
func breaks(t *testing.T) map[string]bool {
	t.Helper()
	var mu sync.Mutex
	found := map[string]bool{}
	labels := map[string]map[string]bool{}
	titles := map[string]map[string]bool{}
	checked := map[string][]string{}
	// note keeps every break of a screen, its title under the part it plays, and the label of every key it names,
	// which the shared keys check on each screen and every other key across all of them, and hands back the screen's
	// breaks. A screen the walks drew before, at the same size and state under the same trail, answers and role,
	// holds the breaks it held then, so it is checked once.
	note := func(m model) []string {
		p, lines := drawnPage(m)
		drawn := fmt.Sprintf("%dx%d %v %q %v %q %q", m.width, m.height, m.state, m.crumbs(), m.answers, m.q.Role, lines)
		mu.Lock()
		broken, seen := checked[drawn]
		mu.Unlock()
		// Hand back the breaks of a screen checked before
		if seen {
			return broken
		}
		broken = screenBreaks(m, p, lines)
		named := hints(lines)
		mu.Lock()
		defer mu.Unlock()
		checked[drawn] = broken
		titled(titles, m, p)
		// Keep every break of a rule on the screen
		for _, b := range broken {
			found[b] = true
		}
		// Keep the label of every key the screen names, a review's action named by its own verb
		for _, h := range named {
			// Leave out the key that takes a review's action
			if r, isReview := m.field.(review); asked(m) && isReview && h[0] == actionKey(r.q.Action) {
				continue
			}
			// Start the labels of a key named the first time
			if labels[h[0]] == nil {
				labels[h[0]] = map[string]bool{}
			}
			labels[h[0]][h[1]] = true
		}
		return broken
	}
	// Walk every path of every home at every size, each walk beside the others
	t.Run("walks", func(t *testing.T) {
		// Walk every home
		for _, h := range menutest.Homes() {
			paths, err := menutest.Walk(h.Home)
			// Stop where the walk through the menu fails
			if err != nil {
				t.Fatalf("%s: %v", h.Name, err)
			}
			first := firstSteps(paths)
			// Walk the home at every size
			for _, size := range ruleSizes {
				// Check every screen and the plan of every path in a subtest of its own
				for i, p := range paths {
					t.Run(fmt.Sprintf("%dx%d/%s/%03d", size[0], size[1], h.Name, i), func(t *testing.T) {
						t.Parallel()
						step := 0
						m, _ := walked(t, h.Home, p, size[0], size[1], func(m model) {
							// Check the screens of the steps no earlier path reached
							if step >= first[i] {
								note(m)
							}
							step++
						})
						note(m)
						// Check the loading, running and failed screens of a path that ends on its result
						if m.state == done {
							// Check every phase of the run
							for _, phase := range phases(m) {
								note(phase)
							}
						}
						// Walk seeded random keys from the path, at the usual size alone as the walks run
						if size == [2]int{usualWidth, usualHeight} {
							randomWalk(t, h.Home, p, i, func(m model, pressed []string) {
								// Stop at every break outside the known ones, with the keys that led to it
								for _, b := range note(m) {
									// Stop at a break outside the known findings
									if _, known := knownBreaks[b]; !known {
										t.Fatalf("%s from %s after %v, on:\n%s", b, menutest.Line(p), pressed, strings.Join(screen(m), "\n"))
									}
								}
							})
						}
						unreviewed := planBreaks(p)
						mu.Lock()
						defer mu.Unlock()
						// Note every command the path runs without its review
						for _, b := range unreviewed {
							found[b] = true
						}
					})
				}
			}
		}
	})
	// Check every screen of the docs at the sizes they hold the rules at
	for _, m := range docsScreensAtSizes(t) {
		note(m)
	}
	// Note every key outside the shared ones the screens name under more than one label
	for k, ls := range labels {
		_, shared := hintLabels[k]
		// Note a key of its own with several labels
		if !shared && len(ls) > 1 {
			found["key hints: "+k+" as "+strings.Join(slices.Sorted(maps.Keys(ls)), ", ")] = true
		}
	}
	// Note every part a question plays under more than one title
	for role, ts := range titles {
		// Note a part with several titles
		if len(ts) > 1 {
			found["title: "+role+" as "+strings.Join(slices.Sorted(maps.Keys(ts)), ", ")] = true
		}
	}
	return found
}

// phases are the screens a run shows on its way to the result a path ends on: the menu at work, a command at work
// with its output off the screen and on it, and the command failed.
func phases(m model) []model {
	working := m
	working.state = loading
	quiet := m
	quiet.state, quiet.shown = running, false
	shown := m
	shown.state, shown.shown, shown.out = running, true, pane{}
	shown.out.add(fixture.Message)
	failed, _ := shown.ended(endMsg{err: errors.New(fixture.Reply)})
	return []model{working, quiet, shown, failed.(model)}
}

// docsScreensAtSizes are the screens of the home the docs show at every size the docs hold the rules at, each reached
// by the shortest way its keys take on a map of the menu drawn once.
func docsScreensAtSizes(t *testing.T) []model {
	t.Helper()
	fillTyped()
	var out []model
	// Reach the screens of the home the docs show
	for _, h := range menutest.Homes() {
		// Leave out every other home
		if h.Name != shownHome {
			continue
		}
		nodes, err := menutest.Map(h.Home, keysOn(t, h.Home))
		// Stop where the map of the menu fails
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		// Reach every screen at every size of the docs
		for _, size := range docsSizes {
			// Reach every screen by its shortest way
			for _, ways := range menutest.Shortest(nodes) {
				m, _ := onHome(t, h.Home, size[0], size[1])
				m, _ = drive(m, replayed(keysOf(ways))...)
				out = append(out, m)
			}
		}
	}
	return out
}

// screenBreaks are the rules a screen breaks, read from the lines it shows: a crumb that shows an inner value or a
// label's note, the rules of the screen's text, a question with an empty list to pick from, and every rule of the
// anatomy switched on.
func screenBreaks(m model, p page, lines []string) []string {
	var out []string
	trail := strings.Join(m.crumbs(), " / ")
	// Check every part of the trail, a view's tab and row each apart
	for c := range strings.SplitSeq(trail, " / ") {
		// Note a part that shows an inner value or a label's note
		if strings.HasPrefix(c, "+") || strings.Contains(c, "(") {
			out = append(out, "crumb: "+c)
		}
	}
	// Note every rule the screen's text breaks
	for _, b := range screentest.Breaks(lines, m.width, m.height) {
		out = append(out, b+": "+trail)
	}
	// Note a choice with an empty list to pick from
	if (m.q.Kind == menu.Select || m.q.Kind == menu.Multi) && len(m.q.Options) == 0 {
		out = append(out, "nothing to pick: "+trail)
	}
	// Check every rule of the anatomy switched on
	for _, r := range anatomy {
		// Check a rule switched on
		if r.off == "" {
			// Name every break by its rule
			for _, b := range r.check(m, p, lines) {
				out = append(out, r.name+": "+b)
			}
		}
	}
	return out
}

// planBreaks are the commands of a path that change the home, outside the instant ones, where the path's last asking
// screen is other than the review.
func planBreaks(p menutest.Path) []string {
	var out []string
	reviewed := len(p.Asked) > 0 && p.Asked[len(p.Asked)-1].Kind == menu.Review
	// Check every command of the plan
	for _, c := range p.Plan {
		line := strings.Join(c.Args, " ")
		// Note a command outside the instant ones that runs without the review
		if len(c.Args) > 0 && !reviewed && !slices.ContainsFunc(slices.Collect(maps.Keys(instant)), func(i string) bool { return strings.HasPrefix(line, i) }) {
			out = append(out, "unreviewed: o3s "+line)
		}
	}
	return out
}

// The menu keeps its rules on every screen and in every plan of every path, at every size it runs at: crumbs show
// labels, lines fit the screen, a choice offers something, a change ends on its review, and every screen keeps the
// rules of the anatomy switched on, except the known breaks a fix still has to remove. Seeded random keys from a
// screen of every path keep the menu to the same rules after every key, the same keys on every run.
func TestTheMenuKeepsItsRulesOnEveryScreen(t *testing.T) {
	// Leave drawing every screen to a full run, which the race detector slows many times over
	if testing.Short() {
		t.Skip("draws every screen of the menu, run it without -short")
	}
	found := breaks(t)

	// Require exactly the known breaks
	if diff := cmp.Diff(slices.Sorted(maps.Keys(knownBreaks)), slices.Sorted(maps.Keys(found))); diff != "" {
		t.Errorf("breaks of the rules (-known +found):\n%s", diff)
	}
}

// Each screen of the walks is checked by the first path that reaches it, so a path checks the screens from the first
// answer it gives that no earlier path gave on the way.
func TestAPathChecksTheScreensNoEarlierPathReached(t *testing.T) {
	t.Parallel()
	pick := func(key string, values ...string) menu.Answer { return menu.Answer{Key: key, Values: values} }
	paths := []menutest.Path{
		{Answers: menu.Answers{pick("group", "cage"), pick("action", "start")}},
		{Answers: menu.Answers{pick("group", "cage"), pick("action", "stop")}},
		{Answers: menu.Answers{pick("group", "host"), pick("action", "stop")}},
		{Answers: menu.Answers{pick("group", "cage"), pick("action", "start"), pick("name", "a")}},
		{Answers: menu.Answers{pick("group", "cage"), pick("action", "start", "stop")}},
	}

	// Require the home screen from the first path, and every later screen from the path that reaches it first
	if diff := cmp.Diff([]int{0, 2, 1, 3, 2}, firstSteps(paths)); diff != "" {
		t.Errorf("first steps (-want +got):\n%s", diff)
	}
}

// firstSteps are, for each path, the first step whose screen no earlier path reaches, where step k is the screen the
// first k answers lead to. The screen a step shows follows from its answers alone, so each screen is checked once.
func firstSteps(paths []menutest.Path) []int {
	reached := map[string]bool{}
	out := make([]int, len(paths))
	// Find the first new step of every path, in the order of the paths
	for i, p := range paths {
		out[i] = len(p.Answers) + 1
		// Mark every step of the path as reached, keeping the first one no earlier path reached
		for k := len(p.Answers); k >= 0; k-- {
			// Keep the step as the path's first new one while no earlier path reached it
			if prefix := fmt.Sprintf("%q", p.Answers[:k]); !reached[prefix] {
				reached[prefix] = true
				out[i] = k
			}
		}
	}
	return out
}
