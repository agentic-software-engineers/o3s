package screentest

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"charm.land/cvt"

	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// Runner names a program that records the screens' cards.
type Runner string

// The runners that record cards: the native build on the test homes, and the browser build on a home kept in the
// browser.
const (
	Native  Runner = "native"
	Browser Runner = "browser"
)

// Main is the runner that records every card a home beside a machine home shows too.
const Main = Native

// The homes of the menu's map whose screens the cards show: the running home where the native build records them,
// and the home beside a machine home where the browser build does.
const (
	NativeHome  = "running"
	BrowserHome = "on-machine"
)

// Shown are the screens the cards show, from the map's screens of every home, each by how it opens: every screen of
// the home Main records on, and every machine home's screen of the running home beside the browser's.
func Shown(states map[string]map[string]string) []string {
	// Show the running home's screens where the native build records them
	if Main == Native {
		return slices.Sorted(maps.Keys(states[NativeHome]))
	}
	out := slices.Collect(maps.Keys(states[BrowserHome]))
	// Take every machine home's screen of the running home
	for id, opens := range states[NativeHome] {
		// Take a screen the browser never shows
		if opens == menu.Machine {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// RequireCards requires the cards file to hold the cards a runner records beside every other runner's, and a card
// for every screen the cards show, and writes the runner's cards afresh where the run asks for it with -update.
func RequireCards(tb testing.TB, file string, owned map[string]string, owns func(id string) bool, shown []string) {
	tb.Helper()
	held, _ := os.ReadFile(file)
	want, err := Merge(held, owned, owns)
	// Stop on a cards file that fails to read
	if err != nil {
		tb.Fatal(err)
	}
	// Write the runner's cards afresh where the run asks for it
	if f := flag.Lookup("update"); f != nil && f.Value.String() == "true" {
		// Stop where the file fails to write
		if err := os.WriteFile(file, want, 0o600); err != nil { //nolint:gosec // the test writes the docs file its caller names
			tb.Fatal(err)
		}
		held = want
	}
	// Require the runner's cards as the file holds them
	if string(held) != string(want) {
		tb.Errorf("%s differs from the cards the run records, run %s again with -update", file, tb.Name())
	}
	var cards map[string]string
	_ = json.Unmarshal(held, &cards)
	// Require a card for every screen the cards show
	if got := slices.Sorted(maps.Keys(cards)); !slices.Equal(got, shown) {
		tb.Errorf("%s holds the screens %v, want %v", file, got, shown)
	}
}

// Owner is the runner that records a screen's card: the native one for a screen of a machine home alone, which the
// browser never shows, and Main for every other.
func Owner(opens string) Runner {
	// Leave a machine home's screen to the native build
	if opens == menu.Machine {
		return Native
	}
	return Main
}

// Card is the screen a terminal of the width and height given shows once it took the bytes drawn, each line feed
// starting its line anew as a terminal behind a tty does, with its styles, each line without the padding at its end
// and without the empty lines below the last.
func Card(width, height int, drawn []byte) string {
	e := cvt.NewEmulator(width, height)
	// Take the terminal's answers to the program's queries away, so the queries never hold the screen up
	go func() { _, _ = io.Copy(io.Discard, e) }()
	defer e.Close()
	_, _ = e.Write(bytes.ReplaceAll(drawn, []byte("\n"), []byte("\r\n")))
	lines := strings.Split(e.Render(), "\n")
	// Trim the padding of every line
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// Frame is the bytes a terminal takes to show a screen's text from its top left corner.
func Frame(content string) []byte {
	return []byte("\x1b[H\x1b[2J" + content)
}

// Merge hands back the cards file with the cards a runner owns put in, and the cards every other runner owns kept as
// the file holds them. owns reports whether the runner owns a screen's card.
func Merge(file []byte, owned map[string]string, owns func(id string) bool) ([]byte, error) {
	cards := map[string]string{}
	// Read the cards the file holds, where it holds any
	if len(file) > 0 {
		// Hand back a file that fails to read
		if err := json.Unmarshal(file, &cards); err != nil {
			return nil, err
		}
	}
	maps.DeleteFunc(cards, func(id, _ string) bool { return owns(id) })
	maps.Copy(cards, owned)
	out, err := json.MarshalIndent(cards, "", "  ")
	return append(out, '\n'), err
}
