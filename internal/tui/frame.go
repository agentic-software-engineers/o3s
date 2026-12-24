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
// content and choices, and the key hints on the terminal's last line.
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
	// hintLines are the gap above the key hints and the line they take.
	hintLines = 2
)

// draw draws the page in the frame, the key hints pinned to the terminal's last line where its height is known.
func (f frame) draw(p page) string {
	lines := strings.Split(screenTop(f.width, f.height, f.dark, f.version, f.place, f.trail), "\n")
	lines = append(lines, make([]string, headerGap)...)
	lines = append(lines, f.heading(p)...)
	// Draw the content line by line, a part that spans several lines included
	if len(p.content) > 0 {
		lines = append(lines, strings.Split(strings.Join(p.content, "\n"), "\n")...)
	}
	last := max(f.height, len(lines)+hintLines) - 1
	lines = append(lines, make([]string, last-len(lines))...)
	return strings.Join(append(lines, footer(f.width, f.dark, p.keys)), "\n")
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

// room is how many lines of content the frame leaves a page below its heading and above the key hints.
func (f frame) room(p page) int {
	return f.height - topLines(f.width, f.height) - headerGap - len(f.heading(p)) - hintLines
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
