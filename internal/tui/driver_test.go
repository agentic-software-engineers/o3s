package tui

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/menu/menutest"
)

// Keys the driver presses beside the ones the tests share.
var (
	up       = tea.KeyPressMsg{Code: tea.KeyUp}
	left     = tea.KeyPressMsg{Code: tea.KeyLeft}
	clearAll = tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
)

// onHome is the app on a home, recording every command it runs, each of which runs inside the test, echoes its
// arguments and succeeds, the ones for the real terminal handed over idle.
func onHome(t *testing.T, h menu.Home, width, height int) (model, *[][]string) {
	t.Helper()
	var ran [][]string
	m := appOn(t, Config{
		Home: func(context.Context) menu.Home { return h },
		Runner: InProcess{Run: func(args []string, _ io.Reader, out, _ io.Writer) (string, error) {
			ran = append(ran, args)
			_, err := fmt.Fprintln(out, strings.Join(append([]string{"ran"}, args...), " "))
			return "", err
		}, Exec: func(c tea.ExecCommand, fn tea.ExecCallback) tea.Cmd {
			ran = append(ran, c.(*inProcessCommand).args)
			return func() tea.Msg { return fn(nil) }
		}},
		Tick: instantTick,
	})
	m.width, m.height = width, height
	m, _ = settle(m, m.Init())
	return m, &ran
}

// screen is what the app shows, stripped of colors, the wordmark and each line's padding at its end, so the masthead
// reads as the version, the place and the trail.
func screen(m model) []string {
	_, lines := drawnPage(m)
	return lines
}

// drawnPage is the page the app shows and the lines the screen reads from it, drawn once, so every check of a screen
// shares one drawing.
func drawnPage(m model) (page, []string) {
	p := m.page()
	lines := strings.Split(stripped(m.frame().draw(p)), "\n")
	// Trim the padding of every line
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return p, besideWordmark(lines)
}

// drawn is a field as the frame draws it on a screen of the size, stripped of colors.
func drawn(f field, width, height int) string {
	fr := frame{width: width, height: height}
	p := f.Head()
	p.content, p.keys = []string{f.View(width, fr.room(p, f.Keys()))}, f.Keys()
	return stripped(fr.draw(p))
}

// besideWordmark cuts the wordmark off the masthead's rows, keeping what stands beside it.
func besideWordmark(lines []string) []string {
	cut := wordmarkWidth + len(mastheadGap)
	out := slices.Clone(lines)
	// Cut the wordmark's columns and the gap off each of its rows
	for i, line := range lines[:min(len(wordmark), len(lines))] {
		out[i] = ansi.Cut(line, cut, ansi.StringWidth(line))
	}
	return out
}

// listOf is the list the field the app shows moves through, and nil for a field lacking one.
func listOf(f field) *list {
	// Take the list of the kind of field
	switch f := f.(type) {
	case choice:
		return &f.list
	case multi:
		return &f.list
	case view:
		_, l := f.current()
		return l
	}
	return nil
}

// moveTo presses ↓ or ↑ until the row with the value is highlighted, and reports whether it got there.
func moveTo(m model, value string) (model, bool) {
	l := listOf(m.field)
	// Report a field lacking rows
	if l == nil {
		return m, false
	}
	i := slices.IndexFunc(l.shown(), func(o menu.Option) bool { return o.Value == value })
	// Report a value outside every row
	if i < 0 {
		return m, false
	}
	key := down
	// Press ↑ for a row above the cursor
	if i < l.cursor {
		key = up
	}
	// Press until the row is highlighted
	for range abs(i - l.cursor) {
		m, _ = drive(m, key)
	}
	return m, true
}

// inGroup opens the app again at the view of a group the way a command line opens the menu at it, the home it reads and
// the runner kept, for a test of the group's own dialog.
func inGroup(t *testing.T, m model, group string) model {
	t.Helper()
	cfg := m.cfg
	cfg.Start = menu.Open(group)
	g := newModel(cfg, m.read)
	g.width, g.height = m.width, m.height
	g, _ = settle(g, g.Init())
	return g
}

// onDiscover opens the Discover tab from the home the way a user does: the Tools tab, then its key to discover.
func onDiscover(t *testing.T, m model) model {
	t.Helper()
	m, _ = drive(toTab(t, m, m.field.(view), "Tools"), keys("d")...)
	return m
}

// chosen moves the cursor onto the row with the value and takes it with Enter, the way a user picks a row.
func chosen(t *testing.T, m model, value string) model {
	t.Helper()
	m, _ = drive(to(t, m, value), enter)
	return m
}

// abs is the distance of a number from zero.
func abs(n int) int {
	return max(n, -n)
}

// marksTo turns the marks of the list in view until exactly the values given are marked.
func marksTo(m model, values []string) model {
	l := listOf(m.field)
	// Turn every row whose mark differs
	for _, o := range slices.Clone(l.shown()) {
		// Turn a row whose mark differs from the one wanted
		if listOf(m.field).marks[o.Value] != slices.Contains(values, o.Value) {
			m, _ = moveTo(m, o.Value)
			m, _ = drive(m, space)
		}
	}
	return m
}

// answer gives the question in view the answer, the way a user does: the arrows to a row and Enter, the marks with
// Space, y or n, the line typed, the tab with the arrows and its key, and a review's action by its key.
func answer(t *testing.T, m model, values []string) model {
	t.Helper()
	// Answer by the kind of field
	switch f := m.field.(type) {
	case choice:
		m = to(t, m, values[0])
		m, _ = drive(m, enter)
	case multi:
		m = marksTo(m, values)
		m, _ = drive(m, enter)
	case confirm:
		key := "n"
		// Press y for yes
		if values[0] == yes {
			key = "y"
		}
		m, _ = drive(m, typed(key)...)
	case text:
		m, _ = drive(m, append(append([]tea.Msg{clearAll}, typed(values[0])...), enter)...)
	case review:
		// Take a removal that asks for the name by typing it back, and any other action by its key
		if f.q.Action.Typed != "" {
			m, _ = drive(m, append(typed(f.q.Action.Typed), enter)...)
		} else {
			m, _ = drive(m, typed(actionKey(f.q.Action))...)
		}
	case view:
		m = toTab(t, m, f, values[0])
		m = inTab(t, m, values[1:])
	case checklist:
		m = toPlace(t, m, f, values[0])
		m, _ = drive(m, enter)
	default:
		t.Fatalf("no way to answer a %T", f)
	}
	return m
}

// toPlace moves a checklist's cursor onto the option with the value.
func toPlace(t *testing.T, m model, c checklist, value string) model {
	t.Helper()
	i := slices.IndexFunc(c.q.Options, func(o menu.Option) bool { return o.Value == value })
	// Stop where every option lacks the value
	if i < 0 {
		t.Fatalf("no option %q on:\n%s", value, strings.Join(screen(m), "\n"))
	}
	key := down
	// Press ↑ for an option above the cursor
	if i < c.cursor {
		key = up
	}
	// Press until the cursor rests on the option itself
	for c.cursor != i {
		m, _ = drive(m, key)
		c = m.field.(checklist)
	}
	return m
}

// to moves to the row with the value, and stops the test where every row lacks it.
func to(t *testing.T, m model, value string) model {
	t.Helper()
	m, ok := moveTo(m, value)
	// Stop where every row lacks the value
	if !ok {
		t.Fatalf("no row %q on:\n%s", value, strings.Join(screen(m), "\n"))
	}
	return m
}

// toTab switches the view to the tab named.
func toTab(t *testing.T, m model, v view, name string) model {
	t.Helper()
	i := slices.IndexFunc(v.q.Tabs, func(tab menu.Tab) bool { return tab.Name == name })
	// Stop where the view lacks the tab
	if i < 0 {
		t.Fatalf("no tab %q on:\n%s", name, strings.Join(screen(m), "\n"))
	}
	key := right
	// Press ← for a tab before the one in view
	if i < v.tab {
		key = left
	}
	// Press until the tab is in view
	for range abs(i - v.tab) {
		m, _ = drive(m, key)
	}
	return m
}

// inTab answers on the tab in view: its key, a new order, its marks, or a row.
func inTab(t *testing.T, m model, values []string) model {
	t.Helper()
	tab, _ := m.field.(view).current()
	k := slices.IndexFunc(tab.Keys, func(k menu.Key) bool { return len(values) > 0 && k.Value == values[0] })
	// Answer the way the tab takes it
	switch {
	case k >= 0:
		m, _ = drive(m, typed(tab.Keys[k].Key)...)
	case len(values) > 1 && values[0] == menu.Order:
		m = to(t, m, values[1])
		m, _ = drive(m, append(typed("m"), down, enter)...)
	case tab.Multi:
		m = marksTo(m, values)
		m, _ = drive(m, enter)
	default:
		m = to(t, m, values[0])
		m, _ = drive(m, enter)
	}
	return m
}

// requireLines requires the screen to show every line given, whole and in the order given, the way lazygit's tests
// assert a view's lines.
func requireLines(t *testing.T, m model, want ...string) {
	t.Helper()
	shown := screen(m)
	at := 0
	// Find every line after the one before it
	for _, w := range want {
		i := slices.Index(shown[at:], w)
		// Stop at a line the screen lacks
		if i < 0 {
			t.Fatalf("screen lacks %q after line %d:\n%s", w, at, strings.Join(shown, "\n"))
		}
		at += i + 1
	}
}

// lacksLine requires every line on the screen to lack the text given.
func lacksLine(t *testing.T, m model, text string) {
	t.Helper()
	// Check every line of the screen
	for _, line := range screen(m) {
		// Stop at a line that holds the text
		if strings.Contains(line, text) {
			t.Fatalf("screen shows %q:\n%s", text, strings.Join(screen(m), "\n"))
		}
	}
}

// homeNamed is the test home of the name given.
func homeNamed(t *testing.T, name string) menu.Home {
	t.Helper()
	i := slices.IndexFunc(menutest.Homes(), func(h menutest.Home) bool { return h.Name == name })
	// Stop at a home the tests lack
	if i < 0 {
		t.Fatalf("no home %q", name)
	}
	return menutest.Homes()[i].Home
}
