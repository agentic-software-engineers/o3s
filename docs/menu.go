// Package docs carries the files the docs site reads that the program reads too.
package docs

import _ "embed"

// Paths lists for every screen of the menu's map the ways that open the menu there, generated with docs/menu.json.
//
//go:embed paths.json
var Paths []byte
