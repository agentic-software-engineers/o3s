//go:build js && wasm

package main

import (
	"context"
	"errors"
	"syscall/js"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/homes"
)

// manifestFile is the manifest each release publishes beside the build, which a page reads before it loads the build.
const manifestFile = "o3s-web.json"

// manifest names what a page may rely on in a build: the version of its API, the homes it starts the menu in, and
// the files the page loads to start it.
type manifest struct {
	// APIVersion changes with every change to the API a page calls.
	APIVersion int `json:"apiVersion"`
	// Homes are the kinds of home the menu starts in.
	Homes []string `json:"homes"`
	// Load names the files of the release the page loads, in the order it loads them: the loader of the toolchain,
	// the module that mounts the page's files and starts the build, and the build.
	Load []string `json:"load"`
}

// published is what this build offers a page, which the manifest names.
var published = manifest{
	APIVersion: 1,
	Homes:      []string{homes.Browser},
	Load:       []string{"wasm_exec.js", "o3s-web.js", "o3s-web.wasm"},
}

// errNoTerminal names a start without the terminal the menu draws on.
var errNoTerminal = errors.New("start needs the terminal's cols and rows, and a write function that takes the bytes the menu draws")

// api is the object a page calls: the API version, the homes, and start, which runs the menu on the page's terminal.
func api() js.Value {
	kinds := make([]any, 0, len(published.Homes))
	// Offer every kind of home the build starts in
	for _, kind := range published.Homes {
		kinds = append(kinds, kind)
	}
	return js.ValueOf(map[string]any{
		"apiVersion": published.APIVersion,
		"homes":      kinds,
		"start":      js.FuncOf(start),
	})
}

// start runs the menu on the terminal a page names by its columns, its rows and the function that writes what the menu
// draws, and hands back the session the page types into and resizes, with a promise that settles once the user leaves.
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
	k := newKeys()
	program := []tea.ProgramOption{
		tea.WithInput(k),
		tea.WithOutput(screen{write: options.Get("write")}),
		tea.WithWindowSize(options.Get("cols").Int(), options.Get("rows").Int()),
	}
	return js.ValueOf(map[string]any{
		"input": js.FuncOf(func(_ js.Value, args []js.Value) any {
			k.add(args[0].String())
			return nil
		}),
		"resize": js.FuncOf(func(_ js.Value, args []js.Value) any {
			k.resize(args[0].Int(), args[1].Int())
			return nil
		}),
		"done": promise(func() error {
			defer k.Close()
			return cli.Menu(context.Background(), program...)
		}),
	})
}

// isTerminal reports whether the options name a terminal by its size and the function that writes to it.
func isTerminal(options js.Value) bool {
	return options.Type() == js.TypeObject && options.Get("cols").Type() == js.TypeNumber &&
		options.Get("rows").Type() == js.TypeNumber && options.Get("write").Type() == js.TypeFunction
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
	executor := js.FuncOf(func(_ js.Value, args []js.Value) any {
		resolve, reject := args[0], args[1]
		go func() {
			err := step()
			// Reject with the error the step fails with
			if err != nil {
				reject.Invoke(js.Global().Get("Error").New(err.Error()))
				return
			}
			resolve.Invoke()
		}()
		return nil
	})
	defer executor.Release()
	return js.Global().Get("Promise").New(executor)
}

// rejected is a promise that rejects with the error given.
func rejected(err error) js.Value {
	return js.Global().Get("Promise").Call("reject", js.Global().Get("Error").New(err.Error()))
}
