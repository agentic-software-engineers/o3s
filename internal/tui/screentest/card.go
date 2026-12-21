package screentest

import (
	"bytes"
	"io"
	"strings"

	"charm.land/cvt"
)

// Card is the screen a terminal of the width and height given shows once it took the bytes drawn, each line feed
// starting its line anew as a terminal behind a tty does, with its styles, each line without the padding at its end
// and without the empty lines below the last.
func Card(width, height int, drawn []byte) string {
	e := cvt.NewEmulator(width, height)
	// Take the terminal's answers to the program's queries away, so the queries never hold the screen up
	go func() { _, _ = io.Copy(io.Discard, e) }()
	defer e.Close()
	_, _ = e.Write(bytes.ReplaceAll(drawn, []byte("\n"), []byte("\r\n")))
	lines := strings.Split(e.Render(), "\n")
	// Trim the padding of every line
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// Frame is the bytes a terminal takes to show a screen's text from its top left corner.
func Frame(content string) []byte {
	return []byte("\x1b[H\x1b[2J" + content)
}
