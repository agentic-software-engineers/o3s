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

// initDialog asks init's questions on init's own trail, which stops at init.
func initDialog(h Home, a Answers) (Question, bool) {
	q, done := initQuestion(h, a)
	q.OffTrail = true
	return q, done
}

// initQuestion asks where a new home runs, each place showing what this machine has for it, then its name, then whether
// it starts at boot where the machine starts homes so, then to confirm.
func initQuestion(h Home, a Answers) (Question, bool) {
	// Ask where the home runs first
	if !a.has("where") {
		return whereQuestion(h), false
	}
	// Ask the name, the folder's name offered
	if !a.has("homeName") {
		return Question{Key: "homeName", Kind: Input, Title: "What is the home called?", Role: "Name", About: "The home goes by this name, which starts as this folder's name.", Default: []string{h.Name}, Check: newName(h.Homes)}, false
	}
	// Ask whether the home starts at boot, where the machine starts homes so, the user's own start offered first
	if h.Boots && a.get("where") != InBrowser && !a.has("boot") {
		return Question{Key: "boot", Kind: Confirm, Title: "Start this home at boot?", Role: "Boot", About: "The machine starts the home's cage once it boots, before anyone logs in.", Default: []string{"no"}}, false
	}
	return ask(a, initReview(h, a))
}

// atBoot reports whether the user chose to start the new home at boot.
func atBoot(a Answers) bool {
	return a.get("boot") == yes
}

// initReview shows the new home's isolation, its name and its start at boot, where the machine asked it, each on a row
// the user edits, and creates the home.
func initReview(h Home, a Answers) Question {
	name := a.get("homeName")
	rows := []Row{{Label: "Isolation", Value: placeName(h, a.get("where")), Edit: "where"}, {Label: "Name", Value: name, Edit: "homeName"}}
	// Show the start at boot where the dialog asked it
	if a.has("boot") {
		boot := "No"
		// Name a start at boot the user chose
		if atBoot(a) {
			boot = "Yes"
		}
		rows = append(rows, Row{Label: "Start at boot", Value: boot, Edit: "boot"})
	}
	return review("Create the o3s home "+name+"?", places[a.get("where")], rows, Action{Verb: "Create", Note: "makes the home"})
}

// placeName is how the isolation a new home runs in shows among the choices.
func placeName(h Home, where string) string {
	options := whereQuestion(h).Options
	i := slices.IndexFunc(options, func(o Option) bool { return o.Value == where })
	// Show a place outside the offered ones as it is
	if i < 0 {
		return where
	}
	return options[i].Shown()
}

// places say where a new home runs.
var places = map[string]string{
	InVM:      "The home runs its cage inside its own VM.",
	InProcess: "The home runs its cage on this machine's kernel.",
	InBrowser: "The home keeps its files in the browser and leaves its cage to a machine.",
}

// whereQuestion offers the places a home runs in, each with what this machine needs for it, the browser's own where
// the menu runs there, and recommends the VM, or the browser where the menu runs there.
func whereQuestion(h Home) Question {
	q := Question{Key: "where", Kind: Checklist, Title: "Which isolation does the home run in?", Role: "Place", About: "The new home runs its cage in the isolation you pick.", Default: []string{InVM}, Options: []Option{
		{Value: InVM, Label: "VM", Detail: "The cage runs on a kernel of its own, inside the home's VM.", Needs: h.VMNeeds},
		{Value: InProcess, Label: "Process", Detail: "The cage runs on this machine's kernel.", Needs: h.ProcessNeeds},
	}}
	recommended := 0
	// Offer the browser home where the menu runs in the browser, and recommend it there
	if h.OnMachine {
		q.Options = append(q.Options, Option{Value: InBrowser, Label: "Browser", Detail: "The home's files stay in the browser to try the menu on."})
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
	if !confirmed(a) {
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
