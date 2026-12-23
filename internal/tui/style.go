// Package tui shows the menu's dialogs and runs their commands in one full-screen app.
package tui

import (
	"charm.land/lipgloss/v2"
)

// The app's one theme.
var (
	accent    = lipgloss.Color("6")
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

// The accent text of artwork's brand/style/tokens.json: deep ocean in its light theme and current cyan in its dark
// one, the same two colors brand/colors/tokens.json names.
var (
	accentLight = lipgloss.Color("#3b6fe0")
	accentDark  = lipgloss.Color("#27bbe5")
)

// accentText is the accent text in the color for the screen's background.
func accentText(dark bool) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.LightDark(dark)(accentLight, accentDark))
}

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
	// minPaneLines keeps room to read output on the smallest screen.
	minPaneLines = 3
	// fieldMargin leaves room beside a text field, and minFieldWidth keeps it wide enough to type in.
	fieldMargin, minFieldWidth = 4, 10
)
