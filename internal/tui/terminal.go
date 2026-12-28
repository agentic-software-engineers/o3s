package tui

import (
	"bytes"
	"io"
	"os"
	"runtime"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
)

// The menu writes every line feed the renderer sends as the moves it means, so the screen draws the same whether the
// terminal takes a line feed as a carriage return too or as a move down alone. Where the program reads keys from a
// terminal outside Windows, the renderer means a move down that keeps the column, which the raw mode it sets gives, and
// the menu writes an index. Everywhere else the renderer means a new line, and the menu writes a carriage return
// before the line feed.
var (
	// index moves down a line and keeps the column.
	index = []byte("\x1bD")
	// newLine moves to the start of the next line.
	newLine = []byte("\r\n")
)

// OwnTerminal are the options that draw the menu on this process's own terminal, every line feed written as the move
// the renderer means, so a process that turns the terminal's output mode back to cooked leaves a settled line as it is.
func OwnTerminal() []tea.ProgramOption {
	return onTerminal(os.Stdin, os.Stdout)
}

// onTerminal are the options that draw the menu on the terminal its input and output reach, every line feed of the
// output written as an index where the renderer means one.
func onTerminal(in, out *os.File) []tea.ProgramOption {
	// Keep the output as it is where the renderer leaves the line feed to the terminal's own mode
	if runtime.GOOS == "windows" || !term.IsTerminal(in.Fd()) {
		return nil
	}
	return []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(indexed{File: out})}
}

// Page is the screen of a page that draws the menu's bytes as a plain terminal does, every line feed written as a new
// line, so the page lays the menu out whether its terminal takes a line feed as a carriage return too or not.
func Page(w io.Writer) io.Writer {
	return moves{w: w, feed: newLine}
}

// indexed is a terminal that takes every line feed written to it as an index.
type indexed struct {
	*os.File
}

// Write writes the bytes with every line feed as an index.
func (i indexed) Write(p []byte) (int, error) {
	return moves{w: i.File, feed: index}.Write(p)
}

// moves is a screen that takes every line feed written to it as the move given.
type moves struct {
	w    io.Writer
	feed []byte
}

// Write writes the bytes with every line feed as the move.
func (m moves) Write(p []byte) (int, error) {
	// Write the bytes as they are where they hold no line feed
	if bytes.IndexByte(p, '\n') < 0 {
		return m.w.Write(p)
	}
	_, err := m.w.Write(bytes.ReplaceAll(p, []byte("\n"), m.feed))
	// Report every byte taken where the whole of them reached the screen
	if err != nil {
		return 0, err
	}
	return len(p), nil
}
