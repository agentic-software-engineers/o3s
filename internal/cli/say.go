package cli

import (
	"io"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/agentic-software-engineers/o3s/internal/tui"
)

// say writes text line by line, each line in the menu's color for its sign, which a terminal shows and any other
// writer, or NO_COLOR, leaves plain.
func say(w io.Writer, text string) {
	// Mark every line by its own sign
	for line := range strings.SplitSeq(text, "\n") {
		_, _ = lipgloss.Fprintln(w, tui.Colored(line))
	}
}
