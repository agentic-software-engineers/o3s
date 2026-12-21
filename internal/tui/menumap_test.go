package tui

import (
	"encoding/json"
	"flag"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/menu/menutest"
	"github.com/agentic-software-engineers/o3s/internal/tui/screentest"
)

// docsMenu is the file that draws the menu for the docs site, one map of screens per home.
var docsMenu = filepath.Join("..", "..", "docs", "menu.json")

// docsScreens is the file that holds every screen of the map on the home the docs show, as the terminal shows it.
var docsScreens = filepath.Join("..", "..", "docs", "screens.json")

// docsPaths is the index of the ways that open the menu at each screen, which the program embeds.
var docsPaths = filepath.Join("..", "..", "docs", "paths.json")

// shownHome is the home whose screens the docs show.
const shownHome = "running"

// pressed collects the keys the driver presses while a test records them.
var pressed *[]tea.Msg

// keysOn records the keys that give an answer on the screen, pressed on the app the way the tests drive it.
func keysOn(t *testing.T, h menu.Home) menutest.Keys {
	t.Helper()
	return func(a menu.Answers, values []string) ([]string, error) {
		m, _ := onHome(t, h, usualWidth, usualHeight)
		// Give the answers that lead to the screen
		for _, x := range a {
			m = answer(t, m, x.Values)
		}
		var keys []tea.Msg
		pressed = &keys
		answer(t, m, values)
		pressed = nil
		return keyNames(keys), nil
	}
}

// keyNames names keys the way the site replays them: a run of typed characters as one text, spaces within it, and
// every other key by its name in capitals.
func keyNames(keys []tea.Msg) []string {
	var out []string
	text := false
	// Name every key, joining typed characters
	for _, msg := range keys {
		k, _ := msg.(tea.KeyPressMsg)
		// Join a typed character to the text before it, and name any other key
		switch {
		case k.Text != "" && text:
			out[len(out)-1] += k.Text
		case k.Text != "" && k.Code != tea.KeySpace:
			out, text = append(out, k.Text), true
		default:
			out, text = append(out, strings.ToUpper(k.String())), false
		}
	}
	return out
}

// menuMap draws the screens of every home with the keys that take each way on.
func menuMap(t *testing.T) map[string]map[string]menutest.Node {
	t.Helper()
	t.Setenv("HOME", fixture.UserHome)
	states := map[string]map[string]menutest.Node{}
	// Draw the screens of every home
	for _, h := range menutest.Homes() {
		nodes, err := menutest.Map(h.Home, keysOn(t, h.Home))
		// Report a menu the walk fails to follow
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		states[h.Name] = nodes
	}
	menutest.MarkMachine(states)
	return states
}

// The docs draw every screen of the menu on every home with the keys that lead on, so the site's map of screens
// follows the menu as it is. Run the tests with -update to write the file afresh.
func TestTheDocsDrawTheMenu(t *testing.T) {
	states := menuMap(t)
	requireDocs(t, docsMenu, map[string]any{"states": states})
	requireDocs(t, docsPaths, menutest.Index(states))
}

// requireDocs requires a file of the docs to hold the value as JSON, and writes it afresh where the run asks for it
// with -update.
func requireDocs(t *testing.T, file string, v any) {
	t.Helper()
	b, _ := json.MarshalIndent(v, "", "  ")
	want := string(b) + "\n"

	// Write the file afresh where the run asks for it
	if f := flag.Lookup("update"); f != nil && f.Value.String() == "true" {
		// Stop where the file fails to write
		if err := os.WriteFile(file, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(file)

	// Require the file to hold the value
	if err != nil || string(got) != want {
		t.Errorf("%s differs from the menu, run go test ./internal/tui -run %s -update: %v", file, t.Name(), err)
	}
}

// typedFor is the line a replay types for a placeholder.
var typedFor = map[string]string{"<value>": fixture.SecretValue}

// Every screen of the map shows where its keys lead: the keys of the shortest way from the main menu, typed lines
// filled in, bring the app to a screen of the node's kind and role. The docs hold every screen the keys reach on the
// home they show, as the terminal shows it.
func TestTheKeysOfTheMapReachEveryScreen(t *testing.T) {
	// Take a typed line for every placeholder
	for key, word := range map[string]string{"hosts": "<host>", "portsTyped": "<port>", "forTyped": "<duration>", "secretName": "<secret>", "store": "<store>", "repos": "<repo>", "typed": "<name>"} {
		lines, _ := menutest.Typed(key)
		typedFor[word] = lines[0]
	}
	states := menuMap(t)
	screens := map[string]string{}
	// Replay every screen of every home
	for _, h := range menutest.Homes() {
		nodes := states[h.Name]
		// Reach every screen by its shortest way
		for id, keys := range shortest(nodes) {
			t.Run(h.Name+"/"+id, func(t *testing.T) {
				m, _ := onHome(t, h.Home, usualWidth, usualHeight)
				m, _ = drive(m, replayed(keys)...)
				n := nodes[id]
				// Keep the card of the home the docs show where the native build records it
				if h.Name == shownHome && screentest.Owner(n.Opens) == screentest.Native {
					screens[id] = screentest.Card(usualWidth, usualHeight, screentest.Frame(m.View().Content))
				}

				// Require a screen of the node's kind and role
				switch {
				case n.Kind == "command" && m.state != done:
					t.Errorf("keys %v end in state %v, want the done screen", keys, m.state)
				case n.Kind != "command" && (m.state != asking || m.q.Role != n.Title):
					t.Errorf("keys %v end at %q in state %v, want %q", keys, m.q.Role, m.state, n.Title)
				}
			})
		}
	}
	shown := states[shownHome]
	requireCards(t, screens, func(id string) bool { return screentest.Owner(shown[id].Opens) == screentest.Native })
}

// requireCards requires the cards file to hold the cards a runner records beside every other runner's, and a card
// for every screen of the home the docs show, and writes the runner's cards afresh where the run asks for it with
// -update.
func requireCards(t *testing.T, owned map[string]string, owns func(id string) bool) {
	t.Helper()
	held, _ := os.ReadFile(docsScreens)
	want, err := screentest.Merge(held, owned, owns)
	// Stop on a cards file that fails to read
	if err != nil {
		t.Fatal(err)
	}
	// Write the runner's cards afresh where the run asks for it
	if f := flag.Lookup("update"); f != nil && f.Value.String() == "true" {
		// Stop where the file fails to write
		if err := os.WriteFile(docsScreens, want, 0o600); err != nil { //nolint:gosec // the test writes the docs file it owns, under a fixed path
			t.Fatal(err)
		}
		held = want
	}
	// Require the runner's cards as the file holds them
	if string(held) != string(want) {
		t.Errorf("%s differs from the cards the native build records, run go test ./internal/tui -run %s -update", docsScreens, t.Name())
	}
	var cards map[string]string
	_ = json.Unmarshal(held, &cards)
	// Require a card for every screen of the home the docs show
	if diff := cmp.Diff(slices.Sorted(maps.Keys(menuMap(t)[shownHome])), slices.Sorted(maps.Keys(cards))); diff != "" {
		t.Errorf("%s holds other screens than the map (-map +cards):\n%s", docsScreens, diff)
	}
}

// shortest is the keys of the shortest way from the main menu to every screen, going only forward.
func shortest(nodes map[string]menutest.Node) map[string][]string {
	out := map[string][]string{menu.MainScreen: nil}
	queue := []string{menu.MainScreen}
	// Visit the screens nearest first
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		// Follow every way forward to a screen not reached yet
		for _, e := range nodes[at].Options {
			// Skip a way back and a screen reached already
			if _, seen := out[e.Next]; e.Back || seen {
				continue
			}
			out[e.Next] = append(append([]string{}, out[at]...), e.Keys...)
			queue = append(queue, e.Next)
		}
	}
	return out
}

// replayed is the key presses of named keys, a placeholder typed as its line.
func replayed(keys []string) []tea.Msg {
	var out []tea.Msg
	// Press every named key, and type every text
	for _, k := range keys {
		// Take the line a placeholder stands for
		if line, ok := typedFor[k]; ok {
			k = line
		}
		out = append(out, named(k)...)
	}
	return out
}

// named is the key presses a name stands for: a key by its name in capitals, and a text by its characters.
func named(k string) []tea.Msg {
	// Press a key by its name
	switch k {
	case "ENTER":
		return []tea.Msg{enter}
	case "DOWN":
		return []tea.Msg{down}
	case "UP":
		return []tea.Msg{up}
	case "LEFT":
		return []tea.Msg{left}
	case "RIGHT":
		return []tea.Msg{right}
	case "SPACE":
		return []tea.Msg{space}
	case "ESC":
		return []tea.Msg{esc}
	case "CTRL+U":
		return []tea.Msg{clearAll}
	}
	return typed(k)
}

// A path names every row of a home by placeholder, so a replay picks the rows of the home it runs on.
func TestAPathNamesRowsByPlaceholder(t *testing.T) {
	rows := menutest.Rows()
	// Look at every way into every screen
	for id, ways := range menutest.Index(menuMap(t)) {
		// Look at every answer of every way
		for _, w := range ways {
			// Look at every value of every answer
			for _, x := range w.Path {
				// Name a value that is a home's row
				for _, v := range x.Values {
					// Require a row named by its placeholder
					if slices.Contains(rows, v) {
						t.Errorf("%s: the path answers %s with the row %s, want its placeholder", id, x.Key, v)
					}
				}
			}
		}
	}
}
