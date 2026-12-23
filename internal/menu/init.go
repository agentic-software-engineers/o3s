package menu

import (
	"errors"
	"fmt"
	"slices"

	"github.com/agentic-software-engineers/o3s/internal/homes"
)

// The places a new home runs in, as the home choice answers them.
const (
	// InVM runs the home in its own VM.
	InVM = "vm"
	// InProcess runs the home's stack on this machine's kernel.
	InProcess = "process"
	// InBrowser keeps the home's files in the browser.
	InBrowser = "browser"
)

// initDialog asks where a new home runs, each place showing what this machine has for it, then its name, then whether
// it starts at boot where the machine starts homes so, then to confirm.
func initDialog(h Home, a Answers) (Question, bool) {
	// Ask where the home runs first
	if !a.has("where") {
		return whereQuestion(h), false
	}
	// Ask the name, the folder's name offered
	if !a.has("homeName") {
		return Question{Key: "homeName", Kind: Input, Title: "Name", Role: "Name", About: "The name the home goes by. It starts as this folder's name.", Default: []string{h.Name}, Check: newName(h.Homes)}, false
	}
	// Ask whether the home starts at boot, where the machine starts homes so, the user's own start offered first
	if h.Boots && a.get("where") != InBrowser && !a.has("boot") {
		return Question{Key: "boot", Kind: Confirm, Title: "Start this home at boot?", Role: "Boot", About: "The machine starts the home's cage once it boots, before anyone logs in.", Default: []string{"no"}}, false
	}
	summary := "Creates the o3s home " + a.get("homeName") + summaries[a.get("where")]
	// Name the start at boot the user chose
	if atBoot(a) {
		summary += ", started at boot"
	}
	return ask(a, Question{Key: "apply", Kind: Confirm, Title: "Apply?", Role: "Approval", Summary: summary, Default: []string{yes}})
}

// atBoot reports whether the user chose to start the new home at boot.
func atBoot(a Answers) bool {
	return a.get("boot") == yes
}

// summaries name where a new home runs, after its name.
var summaries = map[string]string{
	InVM:      ", inside its own VM",
	InProcess: ", on this machine's kernel",
	InBrowser: ", its files kept here and its VM left to a machine home",
}

// whereQuestion offers the places a home runs in, each with what this machine needs for it, the browser's own where
// the menu runs there, and recommends the VM, or the browser where the menu runs there.
func whereQuestion(h Home) Question {
	q := Question{Key: "where", Kind: Checklist, Title: "Where does the home run?", Role: "Place", About: "The new home runs its cage in the place you pick.", Default: []string{InVM}, Options: []Option{
		{Value: InVM, Label: "VM home", Detail: "The VM home runs the cage on a kernel of its own.", Needs: h.VMNeeds},
		{Value: InProcess, Label: "Process home", Detail: "The process home runs the cage on this machine's kernel.", Needs: h.ProcessNeeds},
	}}
	recommended := 0
	// Offer the browser home where the menu runs in the browser, and recommend it there
	if h.OnMachine {
		q.Options = append(q.Options, Option{Value: InBrowser, Label: "Browser home", Detail: "The browser home keeps the home's files to try the menu on."})
		q.Default, recommended = []string{InBrowser}, len(q.Options)-1
	}
	q.Options[recommended].Badge = "recommended"
	return q
}

// newName reads a new home's name: one that follows the rules a home's name follows and that no home on this machine
// goes by, which takes no words of its own.
func newName(taken []string) func(string) (string, error) {
	return func(name string) (string, error) {
		// Turn away a name outside the rules
		if !homes.ValidName(name) {
			return "", errors.New("up to 32 lowercase letters, digits, dashes and underscores, led by a letter or digit")
		}
		// Turn away a name a home on this machine goes by
		if slices.Contains(taken, name) {
			return "", fmt.Errorf("a home named %s stands already, give this one a name of its own", name)
		}
		return "", nil
	}
}

// initPlan makes the home where the user chose under the name the user gave, once the user confirms, handing the
// answers on so init is done asking, and then works on the new home. A home on this machine's kernel runs on the real
// terminal, where init asks for sudo to load the cage's AppArmor profile. Any other home ticks off its steps on the
// menu's screen.
func initPlan(a Answers) []Command {
	// Leave the machine as it was where the user declines
	if a.get("apply") != yes {
		return nil
	}
	name, where := a.get("homeName"), a.get("where")
	made := Command{Args: []string{"init", "--yes", "--name", name, StepsFlag}, Progress: making(name, where, atBoot(a))}
	// Make the home on this machine's kernel on the real terminal
	if where == InProcess {
		made = Command{Args: []string{"init", "--dangerously-skip-vm", "--name", name}, Terminal: true}
	}
	// Start the home at boot where the user chose so
	if atBoot(a) {
		made.Args = append(made.Args, "--start-at-boot")
	}
	return []Command{made, {Home: name}}
}

// making is the progress of a new home: its files, then the steps of its VM where it runs one here, and its start at
// boot where the user chose it. A home whose VM runs here offers its cage next.
func making(name, where string, boot bool) *Progress {
	p := &Progress{
		Title: "Creating the o3s home " + name,
		Done:  "Created the o3s home " + name,
		Steps: []Step{{Key: StepFiles, Name: "Write the home's files"}},
	}
	// Run the steps of the VM where the home's VM runs here, and offer its cage
	if where == InVM {
		p.Steps = append(p.Steps,
			Step{Key: StepVM, Name: "Make the VM", Note: "its first start downloads its image and takes a few minutes"},
			Step{Key: StepHost, Name: "Start the host process"},
			Step{Key: StepStack, Name: "Ready the stack"},
		)
		p.Next = &NextStep{Label: "o3s cage ide", Note: "opens it in the cage", Command: Command{Args: []string{"cage", ide}}}
	}
	// Start the home at boot as the last step where the user chose it
	if boot {
		p.Steps = append(p.Steps, Step{Key: StepBoot, Name: "Start the home at boot"})
	}
	return p
}
