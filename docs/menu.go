// Package docs carries the files the docs site reads that the program reads too.
package docs

import _ "embed"

// Menu is the map of every screen of the menu on every home, with the path that opens the menu at each.
//
//go:embed menu.json
var Menu []byte
