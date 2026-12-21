//go:build js && wasm

package main

import (
	"encoding/json"
	"errors"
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
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/menu/menutest"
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

// browserHome is the home of the map that stands for the browser's home beside a machine home.
const browserHome = "on-machine"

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

// seeded makes the browser's home the test homes show beside a machine home: hosts open for good, for a while and
// past their end, a secret set and one waiting, a store, both its features installed with an option set, and a
// project.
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
	full := shown[slices.IndexFunc(shown, func(h menutest.Home) bool { return h.Name == browserHome })].Home
	c := config.New()
	c.Stores, c.Hosts = []config.Store{{ID: fixture.Store}}, full.Hosts
	// Stop on settings that fail to write
	if err := c.Save(r.Path); err != nil {
		t.Fatalf("Setup: %v", err)
	}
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

// still is how long a screen stays the same before the recording takes it as settled.
const still = 300 * time.Millisecond

// settle waits until the screen stays the same for a while with no work under way, and hands back the screen and
// whether it settled in time.
func (term *terminal) settle() (string, bool) {
	const patience, every = 10 * time.Second, 50 * time.Millisecond
	last, since := "", time.Now()
	// Look at the screen until it stays the same with no work under way
	for start := time.Now(); time.Since(start) < patience; time.Sleep(every) {
		now := term.card()
		// Start the wait anew on a screen that changed
		if now != last {
			last, since = now, time.Now()
			continue
		}
		// Hand back a screen that stayed the same with no work under way
		if time.Since(since) >= still && !strings.Contains(now, "Working…") {
			return now, true
		}
	}
	return last, false
}

// shown is the card of a screen the browser build shows: opened through at where the screen opens at itself, and
// reached by the map's keys from the main menu otherwise.
func shown(t *testing.T, id, opens string, keys []string) (string, bool) {
	t.Helper()
	term := &terminal{}
	write := js.FuncOf(term.write)
	defer write.Release()
	options := map[string]any{"cols": fixture.TerminalColumns, "rows": fixture.TerminalRows, "write": write}
	// Open at the screen itself where it opens there
	if opens == "" {
		options["at"], keys = id, nil
	}
	session := api().Call("start", js.ValueOf(options))
	ended := watched(session.Get("done"))
	term.settle()
	// Press every key of the way to the screen
	for _, k := range keys {
		session.Call("input", pressed(k))
		term.settle()
	}
	card, ok := term.settle()
	session.Call("input", "\x03")
	// Report a menu that fails to open or to leave
	if err := <-ended; err != nil {
		t.Errorf("%s: %v", id, err)
	}
	return card, ok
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

// mapped is a screen of the map as the recording reads it: how it opens and the ways on.
type mapped struct {
	Opens   string `json:"opens"`
	Options []struct {
		Keys []string `json:"keys"`
		Next string   `json:"next"`
		Back bool     `json:"back"`
	} `json:"options"`
}

// shortest is the keys of the shortest way from the main menu to every screen, going only forward.
func shortest(nodes map[string]mapped) map[string][]string {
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
			out[e.Next] = append(slices.Clone(out[at]), e.Keys...)
			queue = append(queue, e.Next)
		}
	}
	return out
}

// The browser build opens every screen of the home it keeps beside a machine home, each through at or by the map's
// keys on a home seeded from the fixtures, and shows the menu there until the user leaves.
func TestTheBrowserBuildOpensItsScreens(t *testing.T) {
	// Take a typed line for every placeholder
	for key, word := range map[string]string{"hosts": "<host>", "portsTyped": "<port>", "forTyped": "<duration>", "secretName": "<secret>", "store": "<store>", "repos": "<repo>", "typed": "<name>"} {
		lines, _ := menutest.Typed(key)
		typedFor[word] = lines[0]
	}
	data, err := os.ReadFile(docsMenu)
	// Stop on a map that fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	var m struct {
		States map[string]map[string]mapped `json:"states"`
	}
	// Stop on a map that fails to decode
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	served(t)
	nodes := m.States[browserHome]
	ways := shortest(nodes)
	fresh := true
	// Open every screen of the home in the order of the names
	for _, id := range slices.Sorted(maps.Keys(nodes)) {
		// Seed the home anew where a run before changed it
		if fresh {
			seeded(t)
		}
		n := nodes[id]
		card, ok := shown(t, id, n.Opens, ways[id])

		// Require a screen that settles under the menu's header
		if !ok || !strings.HasPrefix(ansi.Strip(card), "o3s") {
			t.Errorf("%s: want a settled screen of the menu, got:\n%s", id, card)
		}
		fresh = n.Opens == menu.Runs
	}
}
