//go:build js && wasm

// Command o3s-web runs the o3s menu in a page: it offers the page an API on globalThis.o3s that starts the menu on the
// page's terminal, and keeps the menu's commands inside this one process.
package main

import (
	"syscall/js"

	"github.com/agentic-software-engineers/o3s/internal/release"
)

// version is the version a release build sets.
var version string

func main() {
	release.Version = version
	js.Global().Set("o3s", api())
	// Serve the page's calls for as long as the page lives
	select {}
}
