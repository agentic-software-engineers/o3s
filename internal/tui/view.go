package tui

import (
	"maps"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// view shows a group's tabs, each a list the user searches, picks from, marks or reorders, and takes the tab with the
// row or the key the user picks in it.
type view struct {
	q     menu.Question
	tab   int
	lists []list
	// searching marks a search box that takes what the user types.
	searching bool
}

// newView starts a view at the tab its default names, on the row it names, with every tab's marks in place.
func newView(q menu.Question) view {
	v := view{q: q, lists: make([]list, len(q.Tabs))}
	// Build the list of every tab
	for i, t := range q.Tabs {
		v.lists[i] = list{options: t.Options, header: t.Header, groups: t.Groups}
		// Start the marks of a tab the user marks
		if t.Multi {
			v.lists[i].marks = map[string]bool{}
			// Mark what the tab marks from the start
			for _, m := range t.Marked {
				v.lists[i].marks[m] = true
			}
		}
	}
	// Open at the tab the default names
	if len(q.Default) > 0 {
		v.tab = max(slices.IndexFunc(q.Tabs, func(t menu.Tab) bool { return t.Name == q.Default[0] }), 0)
	}
	// Start on the row the default names
	if len(q.Default) > 1 && len(q.Tabs) > 0 {
		v.lists[v.tab].cursor = max(slices.IndexFunc(q.Tabs[v.tab].Options, func(o menu.Option) bool { return o.Value == q.Default[1] }), 0)
	}
	return v
}

// keep takes over where the user left an earlier view of the same question, by each tab's name: the tab in view and
// the row under its cursor, the search and the box taking keys, and the marks the user left on the rows the earlier
// view held. A row that came in since takes the mark its question gives it.
func (v view) keep(earlier view) view {
	v.lists = slices.Clone(v.lists)
	// Carry every tab's search and marks over to the tab of the same name
	for i, t := range v.q.Tabs {
		j := slices.IndexFunc(earlier.q.Tabs, func(e menu.Tab) bool { return e.Name == t.Name })
		// Leave a tab the earlier view lacked as the question starts it
		if j < 0 {
			continue
		}
		before := earlier.lists[j]
		v.lists[i].filter = before.filter
		// Lay the marks of the rows the earlier view held over the ones the question gives, on a tab that takes them
		if t.Multi {
			marks := maps.Clone(v.lists[i].marks)
			// Take the mark the user left on each row the earlier view held
			for _, o := range before.options {
				marks[o.Value] = before.marks[o.Value]
			}
			v.lists[i].marks = marks
		}
	}
	et, e := earlier.current()
	v.tab = max(slices.IndexFunc(v.q.Tabs, func(t menu.Tab) bool { return t.Name == et.Name }), 0)
	v.searching = earlier.searching
	_, l := v.current()
	// Keep the cursor on the row the user was on, among the rows the search keeps
	if o, ok := e.highlighted(); ok {
		l.cursor = max(slices.IndexFunc(l.shown(), func(p menu.Option) bool { return p.Value == o.Value }), 0)
	}
	return v
}

// current is the tab in view and its list.
func (v view) current() (menu.Tab, *list) {
	// Read a tabless view as one empty tab
	if len(v.q.Tabs) == 0 {
		return menu.Tab{}, &list{}
	}
	return v.q.Tabs[v.tab], &v.lists[v.tab]
}

// answer ends the view with the tab in view and the values given.
func (v view) answer(values ...string) (field, result, tea.Cmd) {
	t, _ := v.current()
	return v, result{outcome: answered, values: append([]string{t.Name}, values...)}, nil
}

// Update follows a key or a click: a click takes the row it lands on, the arrows move and switch tabs, / searches,
// Space marks, m or ctrl+arrows pick a row up, a tab's own keys act, Enter picks or applies, Esc stops a search or
// steps back.
func (v view) Update(msg tea.Msg) (field, result, tea.Cmd) {
	// Take the row a click lands on, as Space marks it on a tab that takes marks and Enter picks it on any other
	if click, isClick := msg.(clickMsg); isClick {
		return v.click(click)
	}
	k, isKey := msg.(tea.KeyPressMsg)
	// Keep the field as it is on anything but a key
	if !isKey {
		return v, result{}, nil
	}
	v.lists = slices.Clone(v.lists)
	t, l := v.current()
	// Carry the row the user holds
	if l.before != nil {
		return v.carry(k, l)
	}
	// Type into the search while it takes what the user types
	if v.searching {
		// Follow the keys that end or edit the search
		switch k.String() {
		case "esc":
			v.searching, l.filter, l.cursor = false, "", 0
		case "enter", "down":
			v.searching = false
		default:
			l.move(k.String(), k.Text, true)
		}
		return v, result{}, nil
	}
	// Act on a key the tab takes
	for _, tk := range t.Keys {
		// Answer with the value of the key pressed
		if k.String() == tk.Key {
			return v.answer(tk.Value)
		}
	}
	// Follow the key the user pressed
	switch k.String() {
	case "esc":
		// Step back where Esc steps back, else clear the search the user left
		if v.Escape() == back {
			return v, result{outcome: back}, nil
		}
		l.filter, l.cursor = "", 0
	case "left", "shift+tab":
		v.tab = (v.tab + len(v.q.Tabs) - 1) % max(len(v.q.Tabs), 1)
	case "right", "tab":
		v.tab = (v.tab + 1) % max(len(v.q.Tabs), 1)
	case "/":
		v.searching = l.searchable()
	case "space":
		// Mark or unmark a row where the tab takes marks
		if t.Multi {
			l.toggle()
		}
	case "m", "ctrl+up", "K", "ctrl+down", "J":
		// Pick a row up where the tab lets rows move, and carry it at once on ctrl+arrows
		if v.movable() {
			l.pick()
			return v.carry(k, l)
		}
	case "enter":
		// Hand back the marks of a tab that takes them
		if t.Multi {
			return v.answer(l.marked()...)
		}
		// Take the highlighted row
		if o, ok := l.highlighted(); ok {
			return v.take(o)
		}
	default:
		l.move(k.String(), "", false)
	}
	return v, result{}, nil
}

// click takes the row a click lands on: it marks the row on a tab that takes marks and picks it on any other, and
// leaves the view as it is where the user holds a row, searches, or the click misses every row.
func (v view) click(c clickMsg) (field, result, tea.Cmd) {
	v.lists = slices.Clone(v.lists)
	t, l := v.current()
	above := tall(v.above(c.width))
	room := c.height - above
	// Leave a held row, an open search and a click beside the rows to the keys
	if l.before != nil || v.searching || !l.clicked(c.line-above, room) {
		return v, result{}, nil
	}
	// Mark the row on a tab that takes marks
	if t.Multi {
		l.toggle()
		return v, result{}, nil
	}
	o, _ := l.highlighted()
	return v.take(o)
}

// take follows a pick of a row: a row that opens a place moves the view there, and any other answers the view.
func (v view) take(o menu.Option) (field, result, tea.Cmd) {
	// Answer with a row that opens no place
	if o.Opens.Tab == "" {
		return v.answer(o.Value)
	}
	return v.open(o.Opens), result{}, nil
}

// open moves the view to a place: the tab it names, its search cleared, with the cursor on the row it names where the
// tab holds that row.
func (v view) open(p menu.Place) view {
	i := slices.IndexFunc(v.q.Tabs, func(t menu.Tab) bool { return t.Name == p.Tab })
	// Stay where the view lacks the tab
	if i < 0 {
		return v
	}
	v.lists = slices.Clone(v.lists)
	v.tab, v.searching = i, false
	l := &v.lists[i]
	l.filter = ""
	// Rest the cursor on the row the place names
	if at := slices.IndexFunc(l.shown(), func(o menu.Option) bool { return o.Value == p.Row }); at >= 0 {
		l.cursor = at
	}
	return v
}

// movable reports whether the user may pick the row under the cursor up: on a tab that lets rows move, with another
// row to move past and the search empty.
func (v view) movable() bool {
	t, l := v.current()
	o, _ := l.highlighted()
	return t.Reorder && len(l.own()) > 1 && l.filter == "" && o.Group == ""
}

// holding reports whether the user holds a row.
func (v view) holding() bool {
	_, l := v.current()
	return l.before != nil
}

// carry follows a key while the user holds a row: the arrows move it within the view, Enter drops it and answers the
// new order, and Esc puts it back.
func (v view) carry(k tea.KeyPressMsg, l *list) (field, result, tea.Cmd) {
	// Follow the key the user pressed
	switch k.String() {
	case "up", "ctrl+up", "K":
		l.shift(-1)
	case "down", "ctrl+down", "J":
		l.shift(1)
	case "enter":
		var order []string
		// Take the value of every row of the tab's own in the new order
		for _, o := range l.own() {
			order = append(order, o.Value)
		}
		moved := !slices.EqualFunc(l.options, l.before, func(a, b menu.Option) bool { return a.Value == b.Value })
		o, _ := l.highlighted()
		l.drop()
		// Answer the new order where the row moved
		if moved {
			return v.answer(append([]string{menu.Order, o.Value}, order...)...)
		}
	case "esc":
		l.putBack()
	}
	return v, result{}, nil
}

// Head is the view's title, its tabs where it has several, and what the tab in view holds.
func (v view) Head() page {
	t, _ := v.current()
	p := page{title: v.q.Title, description: t.About, tab: v.tab}
	// Name the tabs where the view has several
	if len(v.q.Tabs) > 1 {
		// Name every tab
		for _, tab := range v.q.Tabs {
			p.tabs = append(p.tabs, tab.Name)
		}
	}
	return p
}

// View draws the tab's facts, the search box and the rows of the tab in view, or what the tab says while it is empty.
func (v view) View(width, height int) string {
	t, l := v.current()
	lines := v.above(width)
	// Say what the tab holds while it is empty, below its facts
	if len(t.Options) == 0 {
		return strings.Join(append(lines, t.Empty), "\n")
	}
	lines = append(lines, l.view(width, height-tall(lines))...)
	return strings.Join(lines, "\n")
}

// Fit keeps the window of the tab in view where the user scrolled it, within the room below the search box.
func (v view) Fit(width, height int) field {
	v.lists = slices.Clone(v.lists)
	_, l := v.current()
	l.settle(height - tall(v.above(width)))
	return v
}

// above draws the lines above the rows of the tab in view: its facts, and the search box of a tab long enough to need
// it.
func (v view) above(width int) []string {
	t, l := v.current()
	var lines []string
	// Show the tab's facts above its rows
	if len(t.Facts) > 0 {
		lines = append(facts(t.Facts, width), "")
	}
	// Leave the search box out of a tab whose rows fit without it
	if !l.searchable() {
		return lines
	}
	return append(lines, v.search(l, width))
}

// search draws the framed search box, with what the user typed or the hint to search.
func (v view) search(l *list, width int) string {
	inside := dim.Render("⌕ Search…")
	// Show what the user typed, with the cursor while the box takes keys
	if l.filter != "" || v.searching {
		inside = "⌕ " + l.filter
		// Show the cursor while the box takes keys
		if v.searching {
			inside += pointer.Render("▏")
		}
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("8")).Width(max(width-2, minFieldWidth)).Render(" " + inside)
}

// Keys are the keys the view takes now: the search's own while it takes keys, and the tab's otherwise.
func (v view) Keys() []key.Binding {
	t, l := v.current()
	// Name the keys that carry a row while the user holds one
	if l.before != nil {
		return []key.Binding{keyCarry, keySelect, keyBack}
	}
	// Name the keys of the search while it takes keys
	if v.searching {
		return []key.Binding{keyMove, keyType, keySelect, keyBack}
	}
	var keys []key.Binding
	// Name moving through the rows where there are any
	if len(t.Options) > 0 {
		keys = append(keys, keyMove)
	}
	// Name switching where the view has several tabs
	if len(v.q.Tabs) > 1 {
		keys = append(keys, keySwitch)
	}
	// Name marking where the tab takes marks
	if t.Multi && len(t.Options) > 0 {
		keys = append(keys, keyToggle)
	}
	// Name picking a row up where the tab lets rows move
	if v.movable() {
		keys = append(keys, keyPick)
	}
	// Name every key the tab acts on
	for _, tk := range t.Keys {
		keys = append(keys, bind(tk.Key, tk.Help, tk.Key))
	}
	// Name searching where the tab holds enough rows to need it
	if l.searchable() {
		keys = append(keys, keySearch)
	}
	// Name Enter where the tab has rows to take
	if len(t.Options) > 0 {
		keys = append(keys, keySelect)
	}
	return append(keys, keyBack)
}

// Escape steps back once the view is at rest, and otherwise puts a held row back, stops the search, or clears the
// search the user left.
func (v view) Escape() outcome {
	_, l := v.current()
	// Step back where no held row, open search or filter takes Esc first
	if l.before == nil && !v.searching && l.filter == "" {
		return back
	}
	return open
}
