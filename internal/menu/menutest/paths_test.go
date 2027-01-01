package menutest

import (
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/goldentest"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// Every path of the menu on every home reads as one line from the home view to the commands it ends in, each in a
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

// A home walked while its stores still answer gives views without their rows, which a test needs to turn their marks.
func TestALoadedPathHoldsTheRowsOnTheirWay(t *testing.T) {
	h := full()
	paths, err := Walk(Unloaded(h))
	// Stop where the menu fails to walk
	if err != nil {
		t.Fatalf("Setup: Walk() = %v", err)
	}
	i := slices.IndexFunc(paths, func(p Path) bool { return slices.ContainsFunc(p.Asked, menu.Question.Pending) })
	// Stop where every path came in whole
	if i < 0 {
		t.Fatal("Setup: Walk() holds no path with rows on their way")
	}

	got, err := paths[i].Loaded(h)

	// Require every question whole, and the rows of the store in the view
	if err != nil || slices.ContainsFunc(got.Asked, menu.Question.Pending) || !slices.ContainsFunc(got.Asked, func(q menu.Question) bool {
		return slices.ContainsFunc(q.Tabs, func(t menu.Tab) bool { return t.Multi && len(t.Options) == 2 })
	}) {
		t.Errorf("Loaded() = %+v, %v, want the view with the store's two features", got.Asked, err)
	}
}

// A path no longer fits a home that asks something else at its view.
func TestLoadedTurnsAwayAHomeThatAsksSomethingElse(t *testing.T) {
	q := menu.Question{Key: "gone", Tabs: []menu.Tab{{Loading: true}}}

	_, err := Path{Asked: []menu.Question{q}}.Loaded(full())

	// Require the failure
	if err == nil {
		t.Error("Loaded() = nil, want the question the home no longer asks")
	}
}
