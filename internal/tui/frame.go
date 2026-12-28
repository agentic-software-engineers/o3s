package tui

import (
	"strings"

	"charm.land/bubbles/v2/key"
)

// page is what one screen shows in the frame's slots below the header: the title with the tabs beside it, the
// sentence that says what happens, the content and choices, and the keys the screen takes.
type page struct {
	title string
	// tabs are the names of a view's tabs, and tab the one in view.
	tabs        []string
	tab         int
	description string
	content     []string
	keys        []key.Binding
}

// frame is the one layout every screen draws through, top to bottom: the header, the title, the description, the
// content and choices, and the key hints on the terminal's last lines.
type frame struct {
	width, height int
	// dark marks a dark background, which the wordmark draws for.
	dark bool
	// version, place and trail are what the header names beside the wordmark.
	version, place, trail string
}

// Lines the frame takes around a page's heading and content.
const (
	// headerGap sets the header apart from the title.
	headerGap = 1
	// hintGap sets the key hints apart from the content above them.
	hintGap = 1
)

// draw draws the page in the frame, the key hints pinned to the terminal's last lines where its height is known, and
// the content in the room above them, so the screen keeps to the terminal's height.
func (f frame) draw(p page) string {
	lines := f.top(p)
	// Draw the content line by line, a part that spans several lines included
	if len(p.content) > 0 {
		lines = append(lines, strings.Split(strings.Join(p.content, "\n"), "\n")...)
	}
	hints := footer(f.width, f.dark, p.keys)
	taken := strings.Count(hints, "\n") + 1
	first := len(lines) + hintGap
	// Pin the hints to the terminal's last lines where its height is known, the content cut to the room above them
	if f.height > 0 {
		first = max(f.height-taken, 0)
		lines = lines[:min(len(lines), max(first-hintGap, 0))]
	}
	lines = append(lines, make([]string, first-len(lines))...)
	return strings.Join(append(lines, hints), "\n")
}

// top draws the lines above a page's content: the header, the gap below it, and the page's heading.
func (f frame) top(p page) []string {
	lines := strings.Split(screenTop(f.width, f.height, f.dark, f.version, f.place, f.trail), "\n")
	lines = append(lines, make([]string, headerGap)...)
	return append(lines, f.heading(p)...)
}

// heading draws the title with the tabs beside it, the description broken to the width, and the gap that sets a
// description apart from the content.
func (f frame) heading(p page) []string {
	var lines []string
	// Draw the title line where the page has a title or tabs
	if p.title != "" || len(p.tabs) > 0 {
		lines = append(lines, cut(title.Render(p.title)+tabBar(p.tabs, p.tab), f.width))
	}
	// Say what happens, set apart from the content
	if p.description != "" {
		// Dim every line the description breaks into
		for _, l := range wrapped(p.description, f.width) {
			lines = append(lines, dim.Render(l))
		}
		lines = append(lines, "")
	}
	return lines
}

// room is how many lines of content the frame leaves a page below its heading and above the hints of the keys given,
// which break onto as many lines as the width needs.
func (f frame) room(heading page, keys []key.Binding) int {
	hints := strings.Count(footer(f.width, f.dark, keys), "\n") + 1
	return f.height - topLines(f.width, f.height) - headerGap - len(f.heading(heading)) - hintGap - hints
}

// tabBar draws a view's tabs beside its title, the one in view lit.
func tabBar(tabs []string, at int) string {
	var bar strings.Builder
	// Draw every tab, the one in view lit
	for i, tab := range tabs {
		name := " " + tab + " "
		// Light the tab in view
		if i == at {
			name = tabOn.Render(name)
		} else {
			name = dim.Render(name)
		}
		bar.WriteString("  ")
		bar.WriteString(name)
	}
	return bar.String()
}
