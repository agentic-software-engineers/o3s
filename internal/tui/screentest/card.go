package screentest

import (
	"encoding/json"
	"maps"
	"strings"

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

// Owner is the runner that records a screen's card: the native one for a screen of a machine home alone, which the
// browser never shows, and Main for every other.
func Owner(opens string) Runner {
	// Leave a machine home's screen to the native build
	if opens == menu.Machine {
		return Native
	}
	return Main
}

// Card is the screen a terminal of the width and height given shows once it took the bytes drawn, with its styles,
// each line without the padding at its end and without the empty lines below the last.
func Card(width, height int, drawn []byte) string {
	e := cvt.NewEmulator(width, height)
	_, _ = e.Write(drawn)
	lines := strings.Split(e.Render(), "\n")
	// Trim the padding of every line
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// Frame is the bytes a terminal takes to show a screen's text from its top left corner.
func Frame(content string) []byte {
	return []byte("\x1b[H\x1b[2J" + strings.ReplaceAll(content, "\n", "\r\n"))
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
