package menu

import (
	"slices"

	"github.com/agentic-software-engineers/o3s/internal/words"
)

// The parts of an update beside the features: o3s's own binary and the home's image, and the word the image retires.
const (
	CLI   = "cli"
	Image = "image"
	Stack = "stack"
)

// updateDialog shows every part with a newer version, all of them marked, then the review of the marked ones.
func updateDialog(h Home, a Answers) (Question, bool) {
	updates, err := h.Lookup.Updates()
	// End the dialog where what is newer stays unknown
	if err != nil {
		return Question{}, true
	}
	// Show the parts with a newer version first, all of them marked
	if !a.has("view") {
		t := Tab{Name: "Update", About: "Newer versions, all chosen.", Empty: "Everything is up to date.", Header: []string{"PART", "CHANGE"}, Multi: true}
		// Show every part the home runs with what changes, marked
		for _, u := range runsOf(h, updates) {
			t.Options = append(t.Options, Option{Value: u.Target, Label: u.Name, Columns: []Cell{{Value: u.Change}}})
			t.Marked = append(t.Marked, u.Target)
		}
		return Question{Key: "view", Kind: View, Title: "What do you want to update?", Role: "Update", Tabs: []Tab{t}}, false
	}
	_, marked := view(a)
	// End where the marks are empty
	if len(marked) == 0 {
		return Question{}, true
	}
	var rows []Row
	// Show every marked part with what changes
	for _, u := range runsOf(h, updates) {
		// Take a marked part
		if slices.Contains(marked, u.Target) {
			rows = append(rows, Row{Label: u.Name, Value: u.Change})
		}
	}
	return ask(a, review("Update "+words.Count(len(rows), "part", "parts")+"?", "o3s brings each part to its newer version.", rows, Action{Verb: "Update", Note: "updates the parts"}))
}

// runsOf are the updates of the parts the home runs: every part on a machine, and the features alone in a home whose
// VM a machine home runs, which runs neither a cli to replace nor an image.
func runsOf(h Home, updates []Update) []Update {
	// Offer every part a home on a machine runs
	if !h.OnMachine {
		return updates
	}
	return slices.DeleteFunc(slices.Clone(updates), func(u Update) bool { return u.Target == CLI || u.Target == Image })
}

// updatePlan brings the marked parts up to date, and opens the menu again on the new binary where the cli is among
// them.
func updatePlan(_ Home, a Answers) []Command {
	_, marked := view(a)
	// Go back to the view where the marks are empty, as the user chose no part
	if len(marked) == 0 {
		return nil
	}
	// Leave everything as it was where the user declines
	if !confirmed(a) {
		return nil
	}
	return []Command{{Args: append(append([]string{"update"}, marked...), "--yes"), Restart: slices.Contains(marked, CLI)}}
}
