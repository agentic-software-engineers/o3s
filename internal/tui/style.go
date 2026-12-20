// Package tui shows the menu's dialogs and runs their commands in one full-screen app.
package tui

import (
	"charm.land/lipgloss/v2"
)

// The app's one theme.
var (
	accent    = lipgloss.Color("6")
	header    = lipgloss.NewStyle().Bold(true)
	dim       = lipgloss.NewStyle().Faint(true)
	title     = lipgloss.NewStyle().Bold(true)
	pointer   = lipgloss.NewStyle().Foreground(accent).Bold(true)
	marked    = lipgloss.NewStyle().Foreground(accent)
	warning   = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	added     = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	removed   = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	separator = dim.Render(" / ")
	tabOn     = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(accent).Bold(true)
)

// Background is the shade of the screen the app draws on.
type Background int

// The backgrounds the app draws on.
const (
	// TerminalBackground asks the terminal for its background as the app starts, and draws for a dark one until the
	// terminal answers.
	TerminalBackground Background = iota
	// DarkBackground draws for a dark screen.
	DarkBackground
	// LightBackground draws for a light screen.
	LightBackground
)

// textStyles are a text field's styles on a dark background or a light one: a steady cursor, with the prompt and the
// cursor in ink that stands out on the background, and a suggestion's rest dimmed.
func textStyles(dark bool) lineStyles {
	ink := lipgloss.LightDark(dark)(lipgloss.Color("0"), lipgloss.Color("7"))
	return lineStyles{
		Prompt:     lipgloss.NewStyle().Foreground(ink),
		Text:       lipgloss.NewStyle(),
		Suggestion: lipgloss.NewStyle().Foreground(lipgloss.Color("240")),
		Cursor:     lipgloss.NewStyle().Foreground(ink).Reverse(true),
	}
}

// Sizes the screen holds to, whatever the terminal reports.
const (
	// chromeLines are the lines the header, the trail, the gaps and the hint take around the body.
	chromeLines = 5
	// minPaneLines keeps room to read output on the smallest screen.
	minPaneLines = 3
	// fieldMargin leaves room beside a text field, and minFieldWidth keeps it wide enough to type in.
	fieldMargin, minFieldWidth = 4, 10
)
