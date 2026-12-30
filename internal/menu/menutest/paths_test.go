package menutest

import (
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/goldentest"
	"github.com/agentic-software-engineers/o3s/internal/menu"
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

// slow is a lookup whose catalogs are on their way until something waits for one.
type slow struct {
	Lookup
	read *bool
}

// Catalog lists the features the store offers and leaves its catalog read.
func (s slow) Catalog(store string) ([]menu.Offer, error) {
	*s.read = true
	return s.Lookup.Catalog(store)
}

// Peek lists the features the store offers once its catalog is read.
func (s slow) Peek(store string) ([]menu.Offer, bool, error) {
	// Report a catalog still on its way
	if !*s.read {
		return nil, false, nil
	}
	return s.Lookup.Peek(store)
}

// A path walked while the stores still answer holds a view without their rows, which a test needs to turn its marks.
func TestALoadedPathHoldsTheRowsOnTheirWay(t *testing.T) {
	h := full()
	h.Lookup = slow{read: new(false)}
	paths, err := Walk(h)
	// Stop where the menu fails to walk
	if err != nil {
		t.Fatalf("Setup: Walk() = %v", err)
	}
	i := slices.IndexFunc(paths, func(p Path) bool { return slices.ContainsFunc(p.Asked, menu.Question.Pending) })
	// Stop where every path came in whole
	if i < 0 {
		t.Fatal("Setup: Walk() holds no path with rows on their way")
	}

	got := paths[i].Loaded(h)

	// Require every question whole, and the rows of the store in the view
	if slices.ContainsFunc(got.Asked, menu.Question.Pending) || !slices.ContainsFunc(got.Asked, func(q menu.Question) bool {
		return slices.ContainsFunc(q.Tabs, func(t menu.Tab) bool { return t.Multi && len(t.Options) == 2 })
	}) {
		t.Errorf("Loaded() asks %+v, want the view with the store's two features", got.Asked)
	}
}
