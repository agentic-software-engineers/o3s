//go:build js && wasm

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall/js"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/menu/menutest"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/tui/screentest"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// docsMenu is the screen map of the docs by its full path, which holds while the check works in a home's folder.
var docsMenu = func() string {
	dir, _ := os.Getwd()
	return filepath.Join(dir, "..", "..", "docs", "menu.json")
}()

// snapshotBase is the address the page's snapshot of the stores stands at in the recording.
const snapshotBase = "https://snapshot.example/stores/"

// collection is the store's collection as the snapshot serves it: the tool with an option of every kind, and another
// feature, as the test homes' store offers them.
func collection() string {
	c := map[string]any{"features": []map[string]any{
		{"id": fixture.Feature, "version": fixture.Major + ".0.0", "name": fixture.FeatureTitle, "description": fixture.FeatureAbout, "options": map[string]any{
			fixture.Toggle: map[string]any{"type": "boolean", "default": false, "description": fixture.ToggleAbout},
			fixture.Choice: map[string]any{"type": "string", "enum": []string{fixture.ChoiceValue, fixture.OtherChoiceValue}, "default": fixture.ChoiceValue, "description": fixture.ChoiceAbout},
			fixture.Free:   map[string]any{"type": "string", "proposals": []string{fixture.FloatingTag, fixture.Proposal}, "default": fixture.FloatingTag, "description": fixture.FreeAbout},
		}},
		{"id": fixture.OtherFeature, "version": fixture.Major + ".0.0", "description": fixture.OtherFeatureAbout},
	}}
	data, _ := json.Marshal(c)
	return string(data)
}

// served answers the page's requests the way a page that serves the store's snapshot does, and every other request as
// a server that lacks it, so the recording reaches nothing beyond the runner.
func served(t *testing.T) {
	t.Helper()
	before := js.Global().Get("fetch")
	fetch := js.FuncOf(func(_ js.Value, args []js.Value) any {
		status, body := 404, "not found"
		// Serve the store's collection
		if args[0].String() == snapshotBase+fixture.Store+"/devcontainer-collection.json" {
			status, body = 200, collection()
		}
		res := js.Global().Get("Response").New(body, map[string]any{"status": status})
		return js.Global().Get("Promise").Call("resolve", res)
	})
	js.Global().Set("fetch", fetch)
	t.Cleanup(func() {
		js.Global().Set("fetch", before)
		fetch.Release()
	})
	t.Setenv(registry.SnapshotEnv, snapshotBase)
}

// signIn gives every sign-in the home shows signed in a grant in the home's state, as a sign-in in the cage leaves it.
func signIn(t *testing.T, home string, ins []menu.SignIn) {
	t.Helper()
	keep, err := grants.Open(filepath.Join(paths.Home(home), grants.File), time.Now)
	// Stop on grants that fail to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Sign in every sign-in the home shows signed in
	for _, in := range ins {
		// Pass over a sign-in that holds no grant
		if !in.SignedIn {
			continue
		}
		answer := grants.Answer{Media: "application/json", Body: []byte(`{"access_token":"` + fixture.SignedToken + `","expires_in":3600}`)}
		// Stop on a grant that fails to write
		if _, err := keep.Grant(in.Name, grants.Exchange{}, answer); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
}

// seeded makes the browser's home the test homes show beside a machine home: hosts open for good, for a while and
// past their end, a secret set and one waiting, its keys, a store, both its features installed with an option set,
// a project, and a job.
func seeded(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, ".local", "state"))
	t.Setenv("O3S_SECRETS_DIR", filepath.Join(dir, ".config", "o3s"))
	t.Chdir(dir)
	run(t, "init")
	r, err := homes.Load(homes.Default)
	// Stop on a home init left unrecorded
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	shown := menutest.Homes()
	full := shown[slices.IndexFunc(shown, func(h menutest.Home) bool { return h.Name == menutest.BrowserHome })].Home
	c := config.New()
	c.Stores, c.Hosts, c.Jobs, c.OAuth = []config.Store{{ID: fixture.Store}}, full.Hosts, full.Jobs, menutest.OAuth()
	// Hold every key the test home holds
	for _, k := range full.Keys {
		c.Keys = append(c.Keys, k.Key)
	}
	// Stop on settings that fail to write
	if err := c.Save(r.Path); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	signIn(t, r.Name, full.SignIns)
	dc, err := devcontainer.Load(r.Path)
	// Stop on a dev container init left out
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Install every feature the test home installs
	for _, f := range full.Installed {
		options := map[string]any{}
		// Take every option the feature sets
		for k, v := range f.Options {
			options[k] = v
		}
		dc.SetFeature(f.Package, f.Package+":"+f.Tag, options)
	}
	// Stop on a dev container that fails to write
	if err := dc.Save(r.Path); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	ws, err := workspace.Load(home.Workspace(r.Path))
	// Stop on a workspace init left out
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// List every project the test home holds
	for _, p := range full.Projects {
		repo, err := project.Parse(p)
		// Stop on a project that fails to read
		if err != nil {
			t.Fatalf("Setup: %v", err)
		}
		// Stop on a project the workspace refuses
		if err := ws.Add(workspace.Folder{Path: repo.Path()}); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	// Stop on a workspace that fails to write
	if err := ws.Save(home.Workspace(r.Path)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Set the value of every secret the test home holds one for
	for _, s := range full.Secrets {
		// Set a secret that holds a value
		if s.Set {
			run(t, "secret", "add", s.Name)
		}
	}
}

// run runs a command inside the build, the secret's value on its input, and stops the test where it fails.
func run(t *testing.T, args ...string) {
	t.Helper()
	var out strings.Builder
	// Stop on a command that fails
	if err := cli.InProcess(t.Context()).Capture(args, fixture.SecretValue+"\n", &out); err != nil {
		t.Fatalf("Setup: %v: %v\n%s", args, err, out.String())
	}
}

// terminal is the page's terminal in the recording: every byte the menu drew, read as a terminal shows it.
type terminal struct {
	mu    sync.Mutex
	drawn []byte
}

// write takes the bytes the menu draws, as a page's write function does.
func (term *terminal) write(_ js.Value, args []js.Value) any {
	data := make([]byte, args[0].Length())
	js.CopyBytesToGo(data, args[0])
	term.mu.Lock()
	term.drawn = append(term.drawn, data...)
	term.mu.Unlock()
	return nil
}

// card is the screen as the terminal shows it now.
func (term *terminal) card() string {
	term.mu.Lock()
	defer term.mu.Unlock()
	return screentest.Card(fixture.TerminalColumns, fixture.TerminalRows, term.drawn)
}

// reached waits for the screen that shows the trail given once the question before it changed, with no work under
// way, and hands back the screen and whether it came in time. The screens of one action share their trail, so a new
// question shows by its trail, its title or its keys, and a key typed on the way leaves all three as they were.
func (term *terminal) reached(before, trail string) (string, bool) {
	const patience, every = 10 * time.Second, 20 * time.Millisecond
	now := ""
	was := question(strings.Split(ansi.Strip(before), "\n"))
	// Look at the screen until it shows the trail
	for start := time.Now(); time.Since(start) < patience; time.Sleep(every) {
		now = term.card()
		lines := strings.Split(ansi.Strip(now), "\n")
		// Hand back a new question that shows the trail with no work under way
		if question(lines) != was && showsTrail(trailOf(lines), trail) && !strings.Contains(now, "Working…") {
			return now, true
		}
	}
	return now, false
}

// question tells a screen's question apart from the one before it: its trail, its title and the keys it names.
func question(lines []string) [3]string {
	var keys string
	// Take the keys from the last line that holds any
	for i := len(lines) - 1; i >= 0 && keys == ""; i-- {
		keys = strings.TrimSpace(lines[i])
	}
	// Take only the keys from a screen too short to hold a title
	if len(lines) <= titleRow {
		return [3]string{"", "", keys}
	}
	return [3]string{trailOf(lines), strings.TrimSpace(lines[titleRow]), keys}
}

// titleRow is the row of the question's title, past the gap below the masthead.
const titleRow = trailRow + 2

// trailRow is the row of the masthead that carries the trail beside the wordmark's foot.
const trailRow = 2

// trailOf reads the trail of a screen from beside the wordmark, past the padding and the gap that follow its foot.
func trailOf(lines []string) string {
	// Read no trail off a screen too short to hold the masthead
	if len(lines) <= trailRow {
		return ""
	}
	_, trail, _ := strings.Cut(strings.TrimRight(lines[trailRow], " "), "  ")
	return strings.TrimLeft(trail, " ")
}

// showsTrail reports whether a screen shows the trail, whole or cut at its start to the room beside the wordmark.
func showsTrail(shown, trail string) bool {
	end, cut := strings.CutPrefix(shown, "…")
	return shown == trail || (cut && end != "" && strings.HasSuffix(trail, end))
}

// ranOut is what the key hints of a screen end with once the run of its commands ended, where a running screen names
// leaving.
const ranOut = "esc back"

// finished waits for the run of a screen's commands to end, so the home holds all it wrote before the next screen
// seeds it again, and hands back the screen and whether the run ended in time.
func (term *terminal) finished() (string, bool) {
	const patience, every = 10 * time.Second, 20 * time.Millisecond
	now := ""
	// Look at the screen until its footer shows the run ended
	for start := time.Now(); time.Since(start) < patience; time.Sleep(every) {
		now = term.card()
		lines := strings.Split(strings.TrimRight(ansi.Strip(now), "\n "), "\n")
		// Hand back the screen of a run that ended
		if strings.HasSuffix(strings.TrimRight(lines[len(lines)-1], " "), ranOut) {
			return now, true
		}
	}
	return now, false
}

// shown opens a screen of the browser build and hands back the screen where it showed its trail, and whether it did:
// opened through at where the screen opens at itself, and reached by the map's ways from the main menu otherwise, each
// screen on the way showing its own trail before the next keys go in.
func shown(t *testing.T, id, opens string, way []menutest.Edge, trails map[string]string) (string, bool) {
	t.Helper()
	term := &terminal{}
	write := js.FuncOf(term.write)
	defer write.Release()
	options := map[string]any{"cols": fixture.TerminalColumns, "rows": fixture.TerminalRows, "write": write}
	first := menu.MainScreen
	// Open at the screen itself where it opens there
	if opens == "" {
		options["at"], first, way = id, id, nil
	}
	session := api().Call("start", js.ValueOf(options))
	ended := watched(session.Get("done"))
	card, ok := term.reached("", trails[first])
	// Take every way on to the screen, each once the screen before it shows
	for _, h := range way {
		// Stop at a screen that never showed
		if !ok {
			break
		}
		// Press every key of the way, each once the menu took the one before
		for _, k := range h.Keys {
			typedIn(t, session, pressed(k))
		}
		card, ok = term.reached(card, trails[h.Next])
	}
	// Wait for the commands of a screen that runs them to end
	if ok && opens == menu.Runs {
		card, ok = term.finished()
	}
	session.Call("input", "\x03")
	// Report a menu that fails to open or to leave
	if err := <-ended; err != nil {
		t.Errorf("%s: %v", id, err)
	}
	return card, ok
}

// typedIn types the text on the session's terminal and waits for the menu to take all of it.
func typedIn(t *testing.T, session js.Value, text string) {
	t.Helper()
	took := session.Call("input", text)
	// Stop where the page has no promise to learn from
	if took.Type() != js.TypeObject {
		t.Fatalf("input() = %v, want a promise that settles once the menu took the text", took)
	}
	// Stop where the menu refuses the text
	if err := settled(t, took); err != nil {
		t.Fatalf("input(): %v", err)
	}
}

// showing waits for the screen to show the text and hands back the screen and whether it showed in time, the time
// covering the drawing of a frame alone.
func (term *terminal) showing(text string) (string, bool) {
	const patience, every = 10 * time.Second, 20 * time.Millisecond
	now := ""
	// Look at the screen until it shows the text
	for start := time.Now(); time.Since(start) < patience; time.Sleep(every) {
		now = term.card()
		// Hand back a screen that shows the text
		if strings.Contains(ansi.Strip(now), text) {
			return now, true
		}
	}
	return now, false
}

// watched hands the promise's end over on a channel, its handlers in place before the promise can settle, so a page
// never leaves a rejection unhandled.
func watched(promise js.Value) <-chan error {
	ended := make(chan error, 1)
	var resolved, rejected js.Func
	resolved = js.FuncOf(func(js.Value, []js.Value) any {
		ended <- nil
		resolved.Release()
		rejected.Release()
		return nil
	})
	rejected = js.FuncOf(func(_ js.Value, args []js.Value) any {
		ended <- errors.New(args[0].Get("message").String())
		resolved.Release()
		rejected.Release()
		return nil
	})
	promise.Call("then", resolved, rejected)
	return ended
}

// keyBytes are the bytes a terminal sends for each key the map names.
var keyBytes = map[string]string{
	"ENTER": "\r", "DOWN": "\x1b[B", "UP": "\x1b[A", "LEFT": "\x1b[D", "RIGHT": "\x1b[C", "SPACE": " ", "ESC": "\x1b", "CTRL+U": "\x15",
}

// typedFor is the line the recording types for each placeholder of a typed line.
var typedFor = map[string]string{"<value>": fixture.SecretValue}

// pressed is the bytes a terminal sends for a key the map names, a placeholder typed as its line, and any other
// text as it stands.
func pressed(k string) string {
	// Send a named key
	if b, ok := keyBytes[k]; ok {
		return b
	}
	// Type the line a placeholder stands for
	if line, ok := typedFor[k]; ok {
		return line
	}
	return k
}

// The browser build opens every screen of the home it keeps beside a machine home, each through at or by the map's
// keys on a home seeded from the fixtures, and shows the screen under the trail the native build shows there.
func TestTheBrowserBuildOpensItsScreens(t *testing.T) {
	// Take a typed line for every placeholder
	for key, word := range menutest.TypedWords {
		lines, _ := menutest.Typed(key)
		typedFor["<"+word+">"] = lines[0]
	}
	data, err := os.ReadFile(docsMenu)
	// Stop on a map that fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	var m struct {
		States map[string]map[string]menutest.Node `json:"states"`
	}
	// Stop on a map that fails to decode
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	data, err = os.ReadFile(filepath.Join("testdata", "trails.json"))
	// Stop on trails that fail to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	var trails map[string]string
	// Stop on trails that fail to decode
	if err := json.Unmarshal(data, &trails); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	served(t)
	nodes := m.States[menutest.BrowserHome]
	// Require the trail of every screen
	if got, want := slices.Sorted(maps.Keys(trails)), slices.Sorted(maps.Keys(nodes)); !slices.Equal(got, want) {
		t.Fatalf("Setup: trails of %v, want the screens %v", got, want)
	}
	ways := menutest.Shortest(nodes)
	fresh := true
	// Open every screen of the home in the order of the names
	for _, id := range slices.Sorted(maps.Keys(nodes)) {
		// Seed the home anew where a run before changed it
		if fresh {
			seeded(t)
		}
		n := nodes[id]
		card, ok := shown(t, id, n.Opens, ways[id], trails)

		// Require the screen under its own trail
		if !ok {
			t.Errorf("%s: want the screen under the trail %q, got:\n%s", id, trails[id], card)
		}
		fresh = n.Opens == menu.Runs
	}
}

// A tap on a row of the page's menu opens it: the terminal reports the tap as a press and a release in the SGR form,
// as a phone's terminal does, and the menu opens the row the tap lands on.
func TestATapOnThePagesMenuOpensTheRowItLandsOn(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "trails.json"))
	// Stop on trails that fail to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	var trails map[string]string
	// Stop on trails that fail to decode
	if err := json.Unmarshal(data, &trails); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	served(t)
	seeded(t)
	term := &terminal{}
	write := js.FuncOf(term.write)
	defer write.Release()
	session := api().Call("start", js.ValueOf(map[string]any{"cols": fixture.TerminalColumns, "rows": fixture.TerminalRows, "write": write}))
	ended := watched(session.Get("done"))
	card, ok := term.reached("", trails[menu.MainScreen])
	lines := strings.Split(ansi.Strip(card), "\n")
	row := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(strings.TrimLeft(l, " ❯"), "credential") })
	// Stop at a menu that never showed the row
	if !ok || row < 0 {
		t.Fatalf("Setup: main menu lacks the credential row:\n%s", card)
	}

	typedIn(t, session, fmt.Sprintf("\x1b[<0;5;%dM\x1b[<0;5;%dm", row+1, row+1))
	card, ok = term.reached(card, trails["credential"])
	session.Call("input", "\x03")

	// Require the screen of the row tapped
	if !ok {
		t.Errorf("want the screen under the trail %q after the tap, got:\n%s", trails["credential"], card)
	}
	// Report a menu that fails to leave
	if err := <-ended; err != nil {
		t.Errorf("done = %v", err)
	}
}
