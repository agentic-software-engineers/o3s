package menu

import (
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// Values the cage view answers with.
const (
	ide    = "ide"
	shell  = "shell"
	start  = "start"
	stop   = "stop"
	finish = "finish"
)

// cageDialog shows where the VM or the stack stands and offers what applies there, then the confirmation of a
// removal.
func cageDialog(h Home, a Answers) (Question, bool) {
	// Ask what to do with the cage first
	if !a.has("action") {
		return Question{Key: "action", Kind: Select, Title: "Cage", Role: "Cage", Facts: h.Stack, Options: cageActions(h)}, false
	}
	// Confirm a removal, naming what goes
	if a.get("action") == remove {
		lines := []string{"- the stack's containers", "= the home's files and the projects volume stay"}
		// Name the VM and its disks, which hold the projects, and the home's files, which go with it
		if h.VM != "" {
			lines = []string{"- the VM and its disks, with the projects inside", "- the home's files"}
		}
		return ask(a, apply(lines, "Removes the cage", true))
	}
	return Question{}, true
}

// cageActions offers what applies where the cage stands: a VM init has yet to finish is finished, a stopped one
// started, a running one stepped into or stopped, and a home on this machine opened, which raises it, started or
// stopped. Every cage can go.
func cageActions(h Home) []Option {
	var out []Option
	// Offer what the VM's state allows, or what the stack's does
	switch {
	case h.VM == vmstate.Absent || h.VM == vmstate.Unfinished:
		out = []Option{{Value: finish, Label: "Finish making the VM"}}
	case h.VM == vmstate.Stopped:
		out = []Option{{Value: start, Label: "Start"}}
	case h.VM == vmstate.Running:
		out = []Option{{Value: shell, Label: "Open a shell"}, {Value: stop, Label: "Stop"}}
	case stackState(h) == status.Running:
		out = []Option{{Value: ide, Label: "Open in VS Code"}, {Value: shell, Label: "Open a shell"}, {Value: stop, Label: "Stop"}}
	default:
		out = []Option{{Value: ide, Label: "Open in VS Code"}, {Value: shell, Label: "Open a shell"}, {Value: start, Label: "Start"}}
	}
	return append(out, Option{Value: remove, Label: "Remove"})
}

// cagePlan runs what the user chose: a shell on the real terminal, init for a VM it has yet to finish, the cage's
// start, stop or removal, or VS Code.
func cagePlan(a Answers) []Command {
	// Run what the user chose
	switch action := a.get("action"); action {
	case finish:
		return []Command{{Args: []string{"init", "--yes"}}}
	case remove:
		// Leave the cage as it was where the user declines
		if !confirmed(a) {
			return nil
		}
		return []Command{{Args: []string{"cage", "rm", "--yes"}}}
	default:
		return []Command{{Args: []string{"cage", action}, Terminal: action == shell}}
	}
}
