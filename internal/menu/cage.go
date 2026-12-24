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

// cageDialog shows where the VM or the stack stands and offers what applies there, then the review of a start, a stop
// or a removal.
func cageDialog(h Home, a Answers) (Question, bool) {
	// Ask what to do with the cage first
	if !a.has("action") {
		return Question{Key: "action", Kind: Select, Title: "Cage", Role: "Cage", Facts: h.Stack, Options: cageActions(h)}, false
	}
	part := "cage"
	// Name the VM of a home that lives in one
	if h.VM != "" {
		part = "VM"
	}
	// Review a start, a stop or a removal, naming what goes
	switch a.get("action") {
	case start:
		return ask(a, review("Start the "+part+"?", "The "+part+" runs until you stop it.", []Row{{Label: "Home", Value: h.Name}}, Action{Verb: "Start", Note: "starts the " + part}))
	case stop:
		return ask(a, review("Stop the "+part+"?", "The "+part+" stops, and the home's files and projects stay.", []Row{{Label: "Home", Value: h.Name}}, Action{Verb: "Stop", Note: "stops the " + part}))
	case remove:
		return ask(a, cageRemoval(h))
	}
	return Question{}, true
}

// cageRemoval names what goes with the cage and what stays: the stack's containers, or the VM with its disks and the
// home's files. The VM's disks hold the projects, so its removal asks for the home's name typed back.
func cageRemoval(h Home) Question {
	about := "o3s removes what goes and keeps what stays."
	rows := []Row{{Label: "Goes", Value: "the stack's containers"}, {Label: "Stays", Value: "the home's files and the projects volume"}}
	// Name the VM and its disks, which hold the projects, and the home's files, which go with it
	if h.VM != "" {
		rows = []Row{{Label: "Goes", Value: "the VM and its disks, with the projects inside"}, {Label: "Goes", Value: "the home's files"}}
		return removal("Remove the cage?", about, rows, "removes the cage", h.Name)
	}
	return removal("Remove the cage?", about, rows, "removes the cage", "")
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
func cagePlan(h Home, a Answers) []Command {
	// Run what the user chose
	switch action := a.get("action"); action {
	case finish:
		return []Command{{Args: []string{"init", "--yes"}}}
	case remove:
		// Leave the cage as it was where the user steps back or types another name back
		if !removes(a, cageRemoval(h)) {
			return nil
		}
		return []Command{{Args: []string{"cage", "rm", "--yes"}}}
	case start, stop:
		// Leave the cage as it was where the user steps back
		if !confirmed(a) {
			return nil
		}
		return []Command{{Args: []string{"cage", action}}}
	default:
		return []Command{{Args: []string{"cage", action}, Terminal: action == shell}}
	}
}
