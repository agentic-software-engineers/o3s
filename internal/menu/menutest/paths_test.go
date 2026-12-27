package menutest

import (
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/goldentest"
)

// Every path of the menu on every home reads as one line from the main menu to the commands it ends in, each in a
// golden file of its own named by its home and the values of its answers, so a path that comes, goes or changes shows in review and
// changes to different paths touch different files.
func TestEveryPathReadsAsOneLine(t *testing.T) {
	lines := map[string]string{}

	// Write the paths of every home
	for _, h := range Homes() {
		paths, err := Walk(h.Home)
		// Report a menu the walk fails to follow
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		// Keep every path as a line, named by the values of its answers
		for _, p := range paths {
			values := make([]string, len(p.Answers))
			// Name every answer by its values, and a document typed whole by its question's key
			for i, a := range p.Answers {
				values[i] = strings.Join(a.Values, ",")
				// Name a typed document by its key, which keeps the golden's file name within bounds
				if a.Key == "policy" {
					values[i] = "<" + a.Key + ">"
				}
			}
			lines[h.Name+"/"+strings.Join(values, "/")] = Line(p) + "\n"
		}
	}

	goldentest.RequireEach(t, lines)
}
