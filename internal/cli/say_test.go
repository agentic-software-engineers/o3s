package cli

import (
	"bytes"
	"strings"
	"testing"
)

// changeLines are a change as a command prints it, with a hint beneath its error.
const changeLines = "  + example.com:443\n  - example.org\n  ~ mode loose -> strict\nerror: the host is out of reach\n  run it again"

// Off a terminal every line keeps its words alone.
func TestSayWritesPlainLinesOffATerminal(t *testing.T) {
	t.Setenv("TTY_FORCE", "")
	t.Setenv("CLICOLOR_FORCE", "")
	var out bytes.Buffer

	say(&out, changeLines)

	// Require the lines as they read, with no color
	if got := out.String(); got != changeLines+"\n" {
		t.Errorf("say = %q, want %q", got, changeLines+"\n")
	}
}

// NO_COLOR keeps every line plain on a terminal that takes color.
func TestSayHonorsNoColor(t *testing.T) {
	t.Setenv("TTY_FORCE", "1")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "1")
	var out bytes.Buffer

	say(&out, changeLines)

	got := out.String()
	// Require the lines as they read, with no color among the terminal's resets
	if strings.ReplaceAll(got, "\x1b[m", "") != changeLines+"\n" || strings.Contains(got, "\x1b[3") {
		t.Errorf("say = %q, want %q with no color", got, changeLines+"\n")
	}
}

// On a terminal a line takes the color of its sign, and a changed or hinting line stays plain.
func TestSayColorsEachLineBySign(t *testing.T) {
	t.Setenv("TTY_FORCE", "1")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	var out bytes.Buffer

	say(&out, changeLines)

	got := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	want := map[int]string{0: "\x1b[32m", 1: "\x1b[31m", 3: "\x1b[31m"}
	// Check every line for its color
	for i, line := range got {
		code, colored := want[i]
		// Require a sign's color on its line, and none on the others
		if colored && !strings.Contains(line, code) || !colored && strings.Contains(line, "\x1b[") {
			t.Errorf("line %d = %q, want color %q", i, line, code)
		}
	}
}
