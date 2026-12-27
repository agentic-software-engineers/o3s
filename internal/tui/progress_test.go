package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// making is the progress of a home made in three steps, which offers its cage next.
var making = menu.Progress{
	Title: "Creating the o3s home " + fixture.HomeName,
	Done:  "Created the o3s home " + fixture.HomeName,
	Steps: []menu.Step{
		{Key: menu.StepFiles, Name: "Write the home's files"},
		{Key: menu.StepVM, Name: "Make the VM", Note: "its first start downloads its image and takes a few minutes"},
		{Key: menu.StepHost, Name: "Start the host process"},
	},
	Next: &menu.NextStep{Label: "o3s cage ide", Note: "opens it in the cage", Command: menu.Command{Args: []string{"cage", "ide"}}},
}

// makingLine is the command line that makes the home in steps.
const makingLine = "init " + menu.StepsFlag

// stepsScript prints the line of every step given, then the message, and ends with the status given.
func stepsScript(status string, keys ...string) string {
	var lines []string
	// Print the line of every step
	for _, k := range keys {
		lines = append(lines, "echo '"+menu.StepLine(k)+"'")
	}
	return strings.Join(append(lines, "echo '"+fixture.Message+"'", "exit "+status), "; ")
}

// makingHome runs the command that makes the home in steps on an app whose runner answers it with the script given.
func makingHome(t *testing.T, script string) model {
	t.Helper()
	m, _ := anApp(t, map[string]string{makingLine: script})
	p := making
	m, _ = drive(m, plannedMsg{{Args: strings.Fields(makingLine), Progress: &p}})
	return m
}

// A step that starts marks every step before it done, turns as working beside its note, and leaves the steps after it
// pending, each state a symbol and its word after the step's name.
func TestAStepThatStartsTicksOffTheStepsBeforeIt(t *testing.T) {
	p := newProgress(making)

	p = p.started(menu.StepVM)

	// Require the first step ticked off, the second turning with its note and the third waiting
	want := "" +
		"  Write the home's files   ✓ done\n" +
		"  Make the VM              " + turningMark + " " + inAccent(string(status.Working)) + "  its first start downloads its image and takes a few minutes\n" +
		"  Start the host process   · pending"
	if diff := cmp.Diff(want, stripped(strings.Join(p.rows(100), "\n"))); diff != "" {
		t.Errorf("rows differ (-want +got):\n%s", diff)
	}
}

// A command that runs in steps shows its steps in place of its output, and once it succeeds every step ticked off
// under the title of what it did, with the one next step on a row Enter opens, named in the hints beside Esc.
func TestACommandInStepsEndsOnItsStepsAndTheNextStep(t *testing.T) {
	m := makingHome(t, stepsScript("0", menu.StepFiles, menu.StepVM, menu.StepHost))

	// Require the title, every step ticked off and the next step, the output left out
	requireLines(t, m, "Created the o3s home "+fixture.HomeName, "  Write the home's files   ✓ done", "  Make the VM              ✓ done", "  Start the host process   ✓ done", "", "❯ Next: o3s cage ide  opens it in the cage")
	lacksLine(t, m, fixture.Message)
	// Require Enter opening the next step, then Esc, in the hints
	if last := screen(m)[len(screen(m))-1]; last != "enter open · esc back" {
		t.Errorf("hints = %q, want enter open · esc back", last)
	}
}

// A command in steps without a next step ends on its steps with Esc alone in the hints.
func TestACommandInStepsWithoutANextStepEndsOnEscAlone(t *testing.T) {
	m, _ := anApp(t, map[string]string{makingLine: stepsScript("0", menu.StepFiles)})
	p := making
	p.Next = nil
	m, _ = drive(m, plannedMsg{{Args: strings.Fields(makingLine), Progress: &p}})

	// Require Esc alone in the hints
	if last := screen(m)[len(screen(m))-1]; last != "esc back" {
		t.Errorf("hints = %q, want esc back", last)
	}
}

// The hint rule holds a done screen that offers a next step to naming Enter as opening it.
func TestTheHintRuleRequiresEnterBesideANextStep(t *testing.T) {
	m := makingHome(t, stepsScript("0", menu.StepFiles, menu.StepVM, menu.StepHost))
	lines := screen(m)
	lost := append(slices.Clone(lines[:len(lines)-1]), "esc back")

	// Require the screen as it shows within the rule, and one without Enter breaking it
	if shown, without := hintBreaks(m, page{}, lines), hintBreaks(m, page{}, lost); len(shown) != 0 || len(without) == 0 {
		t.Errorf("breaks = %v as shown and %v without Enter, want none and one", shown, without)
	}
}

// Enter on the done screen of a command in steps runs the next step it offers.
func TestEnterRunsTheNextStepOfACommandInSteps(t *testing.T) {
	m := makingHome(t, stepsScript("0", menu.StepFiles, menu.StepVM, menu.StepHost))

	m, _ = drive(m, enter)

	// Require the next step's output
	requireLines(t, m, "ran cage ide")
}

// A command in steps that fails marks the step it failed at as failed, leaves the steps after it pending, and shows its output
// below them.
func TestACommandInStepsThatFailsMarksTheStepItFailedAt(t *testing.T) {
	m := makingHome(t, stepsScript("3", menu.StepFiles, menu.StepVM))

	// Require the step it failed at marked, the next one waiting, and the output below them
	requireLines(t, m, "Creating the o3s home "+fixture.HomeName, "  Write the home's files   ✓ done", "  Make the VM              ✗ failed", "  Start the host process   · pending", "", fixture.Message)
}

// lingerStep is the administrator's step that keeps the test's user's manager running from boot.
const lingerStep = "sudo loginctl enable-linger " + fixture.HostUser

// booting is the progress of a start at boot, which offers the administrator's step where the start waits.
var booting = menu.Progress{
	Title: fixture.Message,
	Done:  fixture.Message,
	Steps: []menu.Step{{Key: menu.StepBoot, Name: "Start at boot", Why: "the user's manager runs from login"}},
	Wait:  &menu.NextStep{Note: "lets the home start before anyone logs in", Command: menu.Command{Args: []string{"autostart", "enable"}, Terminal: true}},
}

// bootingLine is the command line that starts the home at boot in steps.
const bootingLine = "autostart enable " + menu.StepsFlag

// A step the command reports waiting ends waiting beside what it waits on, and the done screen offers the step the
// command named, Enter opening it.
func TestAStepTheCommandReportsWaitingOffersItsStep(t *testing.T) {
	script := "echo '" + menu.StepLine(menu.StepBoot) + "'; echo '" + menu.WaitLine(menu.StepBoot, lingerStep) + "'"
	m, handed := anApp(t, map[string]string{bootingLine: script})
	m.width = 100
	p := booting

	m, _ = drive(m, plannedMsg{{Args: strings.Fields(bootingLine), Quiet: true, Progress: &p}})
	drive(m, enter)

	// Require the step waiting, the administrator's step next, and Enter opening it
	requireLines(t, m, "  Start at boot   ! waiting  the user's manager runs from login", "", "❯ Next: "+lingerStep+"  lets the home start before anyone logs in", "enter open · esc back")
	// Require Enter handing the start at boot to the real terminal
	if len(*handed) != 1 || !strings.HasSuffix((*handed)[0], "ran autostart enable") {
		t.Errorf("handed %v, want autostart enable", *handed)
	}
}

// A step the command leaves unreported as waiting ends done, with nothing offered next.
func TestAStepTheCommandLeavesUnreportedEndsDone(t *testing.T) {
	m, _ := anApp(t, map[string]string{bootingLine: "echo '" + menu.StepLine(menu.StepBoot) + "'"})
	p := booting

	m, _ = drive(m, plannedMsg{{Args: strings.Fields(bootingLine), Quiet: true, Progress: &p}})

	// Require the step done and Esc alone
	requireLines(t, m, "  Start at boot   ✓ done", "esc back")
}

// The state rule holds a done screen the menu draws itself to showing no raw warning line.
func TestTheStateRuleTurnsAwayARawWarningOnTheStepsScreen(t *testing.T) {
	m := makingHome(t, stepsScript("0", menu.StepFiles, menu.StepVM, menu.StepHost))
	lines := screen(m)
	warned := append(slices.Clone(lines[:len(lines)-1]), "warning: "+fixture.Message, lines[len(lines)-1])

	// Require the screen as it shows within the rule, and one with a raw warning breaking it
	if shown, with := stateBreaks(m, page{}, lines), stateBreaks(m, page{}, warned); len(shown) != 0 || len(with) == 0 {
		t.Errorf("breaks = %v as shown and %v with a warning, want none and one", shown, with)
	}
}
