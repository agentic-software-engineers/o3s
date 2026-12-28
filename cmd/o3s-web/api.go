//go:build js && wasm

package main

import (
	"context"
	"errors"
	"sync"
	"syscall/js"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/tui"
)

// manifestFile is the manifest each release publishes beside the build, which a page reads before it loads the build.
const manifestFile = "o3s-web.json"

// manifest names what a page may rely on in a build: the version of its API, the homes it starts the menu in, and
// the files the page loads to start it.
type manifest struct {
	// APIVersion goes up with each release that changes the API a page calls.
	APIVersion int `json:"apiVersion"`
	// Homes are the kinds of home the menu starts in.
	Homes []string `json:"homes"`
	// Load names the files of the release the page loads, in the order it loads them: the loader of the toolchain,
	// the module that mounts the page's files and starts the build, and the build.
	Load []string `json:"load"`
}

// published is what this build offers a page, which the manifest names.
var published = manifest{
	APIVersion: 2,
	Homes:      []string{homes.Browser},
	Load:       []string{"wasm_exec.js", "o3s-web.js", "o3s-web.wasm"},
}

// errNoTerminal names a start without the terminal the menu draws on.
var errNoTerminal = errors.New("start needs the terminal's cols and rows, and a write function that takes the bytes the menu draws")

// errNoScreenName names a start at a screen given by anything but its name in the menu's map.
var errNoScreenName = errors.New("start's at needs the name of a screen in the menu's map, such as secret")

// errNoText names an input without the text the user typed.
var errNoText = errors.New("input needs the text the user typed")

// errNoSize names a resize without the terminal's new cols and rows.
var errNoSize = errors.New("resize needs the terminal's cols and rows, each a whole number above zero")

// schema is the schema of o3s.json as the page reads it, parsed once for the page.
var schema = sync.OnceValue(func() js.Value {
	return js.Global().Get("JSON").Call("parse", string(home.Schema()))
})

// api is the object a page calls: the API version, the build's version, the homes, start, which runs the menu on the
// page's terminal, and the calls that keep the page's editor of o3s.json and the menu in step, with the schema the
// editor checks against. A call that works beside the page, such as input, which settles once the menu took the text,
// hands back a promise that rejects with the reason it fails, and a call that answers at once, such as resize and
// onChange, hands back an Error for arguments it refuses, as a throw from a Go callback would end the build.
func api() js.Value {
	kinds := make([]any, 0, len(published.Homes))
	// Offer every kind of home the build starts in
	for _, kind := range published.Homes {
		kinds = append(kinds, kind)
	}
	return js.ValueOf(map[string]any{
		"apiVersion": published.APIVersion,
		"version":    release.Running(),
		"homes":      kinds,
		"start":      js.FuncOf(start),
		"get":        js.FuncOf(page.get),
		"set":        js.FuncOf(page.set),
		"validate":   js.FuncOf(page.validate),
		"onChange":   js.FuncOf(page.onChange),
		"schema":     schema(),
	})
}

// pageColors are the colors the page's terminal shows, those of the 256-color terminal the menu's cards come from.
const pageColors = colorprofile.ANSI256

// start runs the menu on the terminal a page names by its columns, its rows and the function that writes what the menu
// draws, opened at the screen at names in the menu's map, and hands back the session the page types into and
// resizes, with a promise that settles once the user leaves.
func start(_ js.Value, args []js.Value) any {
	var options js.Value
	// Read the options the page hands over
	if len(args) > 0 {
		options = args[0]
	}
	// Refuse a start without a terminal to draw on
	if !isTerminal(options) {
		return js.ValueOf(map[string]any{"done": rejected(errNoTerminal)})
	}
	at := options.Get("at")
	// Refuse a screen given by anything but its name, null and undefined naming none
	if at.Type() != js.TypeUndefined && at.Type() != js.TypeNull && at.Type() != js.TypeString {
		return js.ValueOf(map[string]any{"done": rejected(errNoScreenName)})
	}
	name := ""
	// Take the screen the page names
	if at.Type() == js.TypeString {
		name = at.String()
	}
	k := newKeys()
	program := []tea.ProgramOption{
		tea.WithInput(k),
		tea.WithOutput(tui.Page(screen{write: options.Get("write")})),
		tea.WithWindowSize(options.Get("cols").Int(), options.Get("rows").Int()),
		tea.WithColorProfile(pageColors),
		tea.WithFilter(k.took),
	}
	return js.ValueOf(map[string]any{
		"input":  js.FuncOf(typed(k)),
		"resize": js.FuncOf(resized(k)),
		"done": promise(func() error {
			defer k.Close()
			reread, stop := page.running()
			defer stop()
			return cli.Menu(context.Background(), cli.Page{At: name, Ran: page.ran, Reread: reread, Options: program, Exec: func(c tea.ExecCommand, fn tea.ExecCallback) tea.Cmd {
				handed := k.hand(c)
				return tea.Exec(handed, handed.ended(fn))
			}})
		}),
	})
}

// typed hands what the user typed on the page's terminal to the menu's input, and hands back a promise that resolves
// once the menu took all of it or ended, and rejects a call without the text.
func typed(k *keys) func(js.Value, []js.Value) any {
	return func(_ js.Value, args []js.Value) any {
		// Refuse a call without the text
		if len(args) < 1 || args[0].Type() != js.TypeString {
			return rejected(errNoText)
		}
		took := k.typed(args[0].String())
		return promise(func() error {
			<-took
			return nil
		})
	}
}

// resized tells the menu the terminal's new size, and hands back the reason a call without a size the terminal takes
// stays unread.
func resized(k *keys) func(js.Value, []js.Value) any {
	return func(_ js.Value, args []js.Value) any {
		// Refuse a call without the cols and the rows
		if len(args) < 2 || !isCount(args[0]) || !isCount(args[1]) {
			return jsError(errNoSize)
		}
		k.resize(args[0].Int(), args[1].Int())
		return nil
	}
}

// isTerminal reports whether the options name a terminal by its size and the function that writes to it.
func isTerminal(options js.Value) bool {
	return options.Type() == js.TypeObject && isCount(options.Get("cols")) && isCount(options.Get("rows")) &&
		options.Get("write").Type() == js.TypeFunction
}

// isCount reports whether a value is a whole number above zero, as a terminal counts its cols and rows.
func isCount(v js.Value) bool {
	return v.Type() == js.TypeNumber && js.Global().Get("Number").Call("isInteger", v).Bool() && v.Int() > 0
}

// screen writes what the menu draws to the page's terminal, as bytes, which keep a character split between two writes
// whole.
type screen struct {
	write js.Value
}

// Write hands the bytes to the page's write function.
func (s screen) Write(p []byte) (int, error) {
	data := js.Global().Get("Uint8Array").New(len(p))
	js.CopyBytesToJS(data, p)
	s.write.Invoke(data)
	return len(p), nil
}

// promise runs a step beside the page and hands back a promise that resolves once it succeeds and rejects with the
// error it fails with.
func promise(step func() error) js.Value {
	return promised(func() (any, error) { return nil, step() })
}

// promised runs a step beside the page and hands back a promise that resolves with the value the step hands back and
// rejects with the error it fails with.
func promised(step func() (any, error)) js.Value {
	executor := js.FuncOf(func(_ js.Value, args []js.Value) any {
		resolve, reject := args[0], args[1]
		go func() {
			v, err := step()
			// Reject with the error the step fails with
			if err != nil {
				reject.Invoke(jsError(err))
				return
			}
			resolve.Invoke(v)
		}()
		return nil
	})
	defer executor.Release()
	return js.Global().Get("Promise").New(executor)
}

// rejected is a promise that rejects with the error given.
func rejected(err error) js.Value {
	return js.Global().Get("Promise").Call("reject", jsError(err))
}

// jsError is the error given as the page reads an error.
func jsError(err error) js.Value {
	return js.Global().Get("Error").New(err.Error())
}
