package tui

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"github.com/charmbracelet/x/ansi"
)

// bind builds a key binding with the help the footer shows for it.
func bind(keyHelp, desc string, keys ...string) key.Binding {
	return key.NewBinding(key.WithKeys(keys...), key.WithHelp(keyHelp, desc))
}

// The keys the fields and the screens take, each with the help the hints show for it, one label per key.
var (
	keyMove     = bind("↑/↓", "move", "up", "down")
	keyOpen     = bind("enter", "open", "enter")
	keySwitch   = bind("←/→", "switch", "left", "right", "tab", "shift+tab")
	keyType     = bind("type", "to search", "")
	keySearch   = bind("/", "search", "/")
	keyToggle   = bind("space", "toggle", "space")
	keyPick     = bind("m", "reorder", "m", "ctrl+up", "ctrl+down", "K", "J")
	keyCarry    = bind("↑/↓", "move", "up", "down", "ctrl+up", "ctrl+down", "K", "J")
	keySelect   = bind("enter", "select", "enter")
	keyConfirm  = bind("enter", "confirm", "enter")
	keyComplete = bind("tab", "complete", "tab")
	keyBack     = bind("esc", "back", "esc")
	keyQuit     = bind("esc", "quit", "esc")
	keyPage     = bind("pgup/pgdn", "scroll", "pgup", "pgdown")
	keyYesNo    = bind("y/n", "answer", "y", "n")
	keyLeave    = bind("ctrl+c", "quit", "ctrl+c")
)

// hintOrder is the order the hints name the keys in, by the help of each key: moving first, then the keys that act on
// the row, typing, Enter and Esc, and leaving last. A key outside it, such as one a view's tab acts on, stands after
// the digits and the answers.
var hintOrder = []string{"↑/↓", "pgup/pgdn", "←/→", "space", "m", "1-", "y/n", "", "type", "/", "tab", "enter", takes, "esc", "ctrl+c"}

// takes marks the binding of a key that takes a screen's action, which the hints name right after Enter.
const takes = "+takes"

// action binds the key that takes a screen's action, named by the action's verb.
func action(k, verb string) key.Binding {
	return bind(k, verb, k, takes)
}

// rank is where a key stands in the order of the hints.
func rank(b key.Binding) int {
	// Place the key that takes the action by its mark
	if slices.Contains(b.Keys(), takes) {
		return slices.Index(hintOrder, takes)
	}
	k := b.Help().Key
	// Find the key's place, the digits by their start
	for i, o := range hintOrder {
		// Take the place of the key, or of the digits
		if o != "" && (k == o || o == "1-" && strings.HasPrefix(k, o)) {
			return i
		}
	}
	return slices.Index(hintOrder, "")
}

// digits is the binding of the digits that pick one of n numbered options.
func digits(n int) key.Binding {
	keys := make([]string, n)
	// Bind every digit up to the last option
	for i := range keys {
		keys[i] = strconv.Itoa(i + 1)
	}
	return bind("1-"+strconv.Itoa(n), "choose", keys...)
}

// hintSeparator sets the keys of a line of hints apart.
const hintSeparator = " · "

// footer draws the keys that apply now in the order of the hints, each key in the accent text of the screen's
// background and its action dim, on the lines hintRows breaks them onto.
func footer(width int, dark bool, bindings []key.Binding) string {
	h := help.New()
	h.ShortSeparator = hintSeparator
	h.Styles.ShortKey, h.Styles.ShortDesc, h.Styles.ShortSeparator, h.Styles.Ellipsis = accentText(dark), dim, dim, dim
	var lines []string
	// Draw every line of keys, a line a single key runs past the width with cut at the edge
	for _, row := range hintRows(width, bindings) {
		lines = append(lines, cut(h.ShortHelpView(row), width))
	}
	return strings.Join(lines, "\n")
}

// hintRows are the keys that apply now in the order of the hints, broken onto a further line before a key that runs
// past the width, so every key shows. Each key counts as wide as its label and action, which the colors of the hints
// leave as they are, so the lines are known without drawing them.
func hintRows(width int, bindings []key.Binding) [][]key.Binding {
	bindings = slices.Clone(bindings)
	slices.SortStableFunc(bindings, func(a, b key.Binding) int { return rank(a) - rank(b) })
	gap := ansi.StringWidth(hintSeparator)
	var rows [][]key.Binding
	start, used := 0, 0
	// Start a further line before every key that runs past the width
	for end, b := range bindings {
		// Leave out a key that is off, which the hints skip
		if !b.Enabled() {
			continue
		}
		w := ansi.StringWidth(b.Help().Key) + 1 + ansi.StringWidth(b.Help().Desc)
		// Close the line before the key where the key runs past the width
		if width > 0 && used > 0 && used+gap+w > width {
			rows = append(rows, bindings[start:end])
			start, used = end, 0
		}
		// Count the separator before a key on a line already started
		if used > 0 {
			used += gap
		}
		used += w
	}
	return append(rows, bindings[start:])
}
