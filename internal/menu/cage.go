package menu

import (
	"slices"

	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// Values the cage view answers with.
const (
	autostart = "autostart"
	finish    = "finish"
	ide       = "ide"
	logs      = "logs"
	rebuild   = "rebuild"
	shell     = "shell"
	start     = "start"
	stop      = "stop"
)

// The cage view's tabs.
const (
	cageTab = "Cage"
	logsTab = "Logs"
)

// cageView shows the cage in two tabs: where the VM or the stack stands with what applies there, and the logs.
func cageView(h Home) Question {
	cage := Tab{Name: cageTab, About: "Where the cage stands, and what you can do with it.", Facts: cageFacts(h), Options: cageActions(h)}
	collect := Tab{Name: logsTab, About: "The logs o3s and the engine keep about the cage.", Options: []Option{{Value: logs, Label: "Collect every log", Columns: []Cell{{Value: "into a new folder"}}}}}
	return Question{Key: "view", Kind: View, Title: "What do you want to do?", Role: "Cage", Tabs: []Tab{cage, collect}}
}

// cageAction is what the user picked in the cage view, and empty before the pick.
func cageAction(a Answers) string {
	_, picked := view(a)
	// Read a view awaiting its pick as empty
	if len(picked) == 0 {
		return ""
	}
	return picked[0]
}

// cageDialog shows where the VM or the stack stands and how the home starts, offers what applies there and the logs,
// then the review of a start, a stop, a rebuild, a removal or a switch of the start at boot.
func cageDialog(h Home, a Answers) (Question, bool) {
	// Show the cage's view first
	if !a.has("view") {
		return cageView(h), false
	}
	part := "cage"
	// Name the VM of a home that lives in one
	if h.VM != "" {
		part = "VM"
	}
	// Review a start, a stop, a rebuild or a removal, naming what goes
	switch cageAction(a) {
	case start:
		return ask(a, review("Start the "+part+"?", "The "+part+" runs until you stop it.", []Row{{Label: "Home", Value: h.Name}}, Action{Verb: "Start", Note: "starts the " + part}))
	case stop:
		return ask(a, review("Stop the "+part+"?", "The "+part+" stops, and the home's files and projects stay.", []Row{{Label: "Home", Value: h.Name}}, Action{Verb: "Stop", Note: "stops the " + part}))
	case rebuild:
		return ask(a, review("Rebuild the cage?", "o3s makes the cage again from the home's files, and the projects stay.", []Row{{Label: "Home", Value: h.Name}}, Action{Verb: "Rebuild", Note: "rebuilds the cage"}))
	case remove:
		return ask(a, cageRemoval(h))
	case autostart:
		return ask(a, startSwitch(h))
	}
	return Question{}, true
}

// cageRemoval names what goes with the cage and what stays: the stack's containers, or the VM with its disks and the
// home's files.
func cageRemoval(h Home) Question {
	rows := []Row{{Label: "Goes", Value: "the stack's containers, with the cage's SSH host key"}, {Label: "Stays", Value: "the home's files and the projects volume"}}
	// Name the VM and its disks, which hold the projects, and the home's files, which go with it
	if h.VM != "" {
		rows = []Row{{Label: "Goes", Value: "the VM and its disks, with the projects inside"}, {Label: "Goes", Value: "the home's files"}}
	}
	return removal("Remove the cage?", "o3s removes what goes and keeps what stays.", rows, "removes the cage", cageLost(h))
}

// cageLost is the name a cage's removal asks typed back: the home's, where the VM's disks hold the projects, and none
// where the projects volume stays.
func cageLost(h Home) string {
	// Ask for the home's name where the VM goes with the projects
	if h.VM != "" {
		return h.Name
	}
	return ""
}

// homeStart is one way a home starts: the word its fact shows, the action that switches to it, the review of that
// switch, and the autostart command that makes it.
type homeStart struct {
	Word, Label, Title, About, Verb, Note, Command string
}

// The two ways a home starts.
var (
	startAtBoot = homeStart{
		Word: "at boot", Label: "Start at boot", Title: "Start the home at boot?",
		About: "The machine starts the home's cage once it boots, before anyone logs in.",
		Verb:  "Enable", Note: "starts the home at boot", Command: "enable",
	}
	startByHand = homeStart{
		Word: "by hand", Label: "Start by hand", Title: "Start the home by hand?",
		About: "The cage stays stopped after a boot until you start it.",
		Verb:  "Disable", Note: "leaves the home's start to you", Command: "disable",
	}
)

// starts hands back how the home starts now and the start the switch turns it to.
func starts(h Home) (current, next homeStart) {
	// Turn a home started at boot back to the user
	if h.AtBoot {
		return startAtBoot, startByHand
	}
	return startByHand, startAtBoot
}

// startSwitch reviews the switch of a home's start to the other way it starts.
func startSwitch(h Home) Question {
	_, next := starts(h)
	rows := []Row{{Label: "Home", Value: h.Name}, {Label: "Starts", Value: next.Word}}
	return review(next.Title, next.About, rows, Action{Verb: next.Verb, Note: next.Note})
}

// startCommand switches the home's start in one step, quiet as its step shows the outcome. A start at boot names its
// step and reports where it waits on the user's manager, which runs from login, and the menu then offers the
// administrator's step the command names, on the real terminal where sudo asks for the password.
func startCommand(h Home) Command {
	_, next := starts(h)
	p := &Progress{Title: "Switching the home's start", Done: "Switched the home's start", Steps: []Step{{Name: next.Label}}}
	c := Command{Args: []string{"autostart", next.Command}, Quiet: true, Progress: p}
	// Ask the start at boot for its step and the wait it reports, and keep the administrator's step to offer then
	if next == startAtBoot {
		c.Args = append(c.Args, StepsFlag)
		p.Steps[0] = bootStep(next.Label)
		p.Wait = lingering()
	}
	return c
}

// bootStep is the step that starts a home at boot under the name given, which waits on the user's manager where it
// runs from login.
func bootStep(name string) Step {
	return Step{Key: StepBoot, Name: name, Why: "the user's manager runs from login"}
}

// lingering is the step a start at boot offers where it waits on the user's manager: autostart enable again, on the
// real terminal where sudo asks for the administrator's password.
func lingering() *NextStep {
	return &NextStep{Note: "lets the home start before anyone logs in", Command: Command{Args: []string{"autostart", startAtBoot.Command}, Terminal: true}}
}

// cageFacts are where the VM or the stack stands, and how the home starts where the machine starts homes at boot.
func cageFacts(h Home) []Fact {
	// Name the stack alone where the machine starts homes at the user's login alone
	if !h.Boots {
		return h.Stack
	}
	current, _ := starts(h)
	return append(slices.Clone(h.Stack), Fact{Label: "Starts", Value: current.Word})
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
		out = []Option{{Value: shell, Label: "Open a shell"}, {Value: stop, Label: "Stop"}, {Value: rebuild, Label: "Rebuild"}}
	case stackState(h) == status.Running:
		out = []Option{{Value: ide, Label: "Open in VS Code"}, {Value: shell, Label: "Open a shell"}, {Value: stop, Label: "Stop"}, {Value: rebuild, Label: "Rebuild"}}
	default:
		out = []Option{{Value: ide, Label: "Open in VS Code"}, {Value: shell, Label: "Open a shell"}, {Value: start, Label: "Start"}}
	}
	// Offer to switch the start at boot where the machine starts homes so
	if h.Boots {
		_, next := starts(h)
		out = append(out, Option{Value: autostart, Label: next.Label})
	}
	return append(out, Option{Value: remove, Label: "Remove"})
}

// cagePlan runs what the user chose: a shell on the real terminal, init for a VM it has yet to finish, the cage's
// start, stop, rebuild or removal, the switch of its start at boot, the logs collected, or VS Code.
func cagePlan(h Home, a Answers) []Command {
	// Run what the user chose
	switch action := cageAction(a); action {
	case finish:
		return []Command{{Args: []string{"init", "--yes"}}}
	case remove:
		// Leave the cage as it was where the user steps back or types another name back
		if !removes(a, cageLost(h)) {
			return nil
		}
		return []Command{{Args: []string{"cage", "rm", "--yes"}}}
	case autostart:
		// Leave the start as it was where the user steps back
		if !confirmed(a) {
			return nil
		}
		return []Command{startCommand(h)}
	case start, stop, rebuild:
		// Leave the cage as it was where the user steps back
		if !confirmed(a) {
			return nil
		}
		return []Command{{Args: []string{"cage", action}}}
	case "":
		return nil
	default:
		return []Command{{Args: []string{"cage", action}, Terminal: action == shell}}
	}
}
