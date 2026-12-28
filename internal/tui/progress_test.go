package tui

import (
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/report"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// making is the progress of a home made in steps, which offers its cage next.
var making = menu.Progress{
	Title: "Creating the o3s home " + fixture.HomeName,
	Done:  "Created the o3s home " + fixture.HomeName,
	Next:  &menu.NextStep{Label: "o3s cage ide", Note: "opens it in the cage", Command: menu.Command{Args: []string{"cage", "ide"}}},
}

// The steps the home is made in, as the command reports them.
var (
	filesStep = report.Planned{Key: "files", Title: "Write the home's files"}
	vmStep    = report.Planned{Key: "vm", Title: "Make the VM"}
	hostStep  = report.Planned{Key: "host", Title: "Start the host process"}
)

// plan is the event that lays out the home's three steps.
var plan = report.Event{Kind: report.PlanEvent, Steps: []report.Planned{filesStep, vmStep, hostStep}}

// started is the event that starts a step.
func started(p report.Planned) report.Event {
	return report.Event{Kind: report.StartEvent, Key: p.Key, Title: p.Title}
}

// settled is the event that settles a step as done.
func settled(p report.Planned) report.Event {
	return report.Event{Kind: report.DoneEvent, Key: p.Key}
}

// ranAll are the events of a command that takes the planned steps in turn, the last one still running.
var ranAll = []report.Event{plan, started(filesStep), settled(filesStep), started(vmStep), settled(vmStep), started(hostStep)}

// makingLine is the command line that makes the home in steps, as the menu runs it.
const makingLine = "init " + report.EventsFlag

// eventsScript prints every event given as the command reports it, then the message, and ends with the status given.
func eventsScript(status string, events ...report.Event) string {
	var lines []string
	// Print every event on a line of its own
	for _, e := range events {
		data, _ := json.Marshal(e)
		lines = append(lines, "printf '%s\\n' '"+strings.ReplaceAll(string(data), "'", `'\''`)+"'")
	}
	return strings.Join(append(lines, "echo '"+fixture.Message+"'", "exit "+status), "; ")
}

// makingHome runs the command that makes the home in steps on an app whose runner answers it with the script given.
func makingHome(t *testing.T, script string) model {
	t.Helper()
	m, _ := anApp(t, map[string]string{makingLine: script})
	p := making
	m, _ = drive(m, plannedMsg{{Args: []string{"init"}, Progress: &p}})
	return m
}

// A step that starts turns as working beside its note, after the steps done before it and above the steps still
// pending, each state a symbol and its word after the step's title.
func TestAStepThatStartsTurnsBetweenDoneAndPendingSteps(t *testing.T) {
	p := newProgress(making).took(plan).took(started(filesStep))

	p = p.took(report.Event{Kind: report.DoneEvent, Key: filesStep.Key}).took(started(vmStep)).took(report.Event{Kind: report.NoteEvent, Key: vmStep.Key, Text: "takes a few minutes"})

	// Require the first step ticked off, the second turning with its note and the third pending
	want := "" +
		"  Write the home's files   ✓ done\n" +
		"  Make the VM              " + turningMark + " " + inAccent(string(status.Working)) + "  takes a few minutes\n" +
		"  Start the host process   · pending"
	if diff := cmp.Diff(want, stripped(strings.Join(p.rows(100), "\n"))); diff != "" {
		t.Errorf("rows differ (-want +got):\n%s", diff)
	}
}

// A step that moves bytes shows how far it went beside its state.
func TestAStepThatMovesBytesShowsHowFarItWent(t *testing.T) {
	p := newProgress(making).took(started(vmStep)).took(report.Event{Kind: report.SizeEvent, Key: vmStep.Key, Total: fixture.StepBytes, Unit: report.Bytes})

	p = p.took(report.Event{Kind: report.AddEvent, Key: vmStep.Key, Count: fixture.StepBytes / 2})

	// Require the share and both sizes beside the working state
	if row := stripped(p.rows(100)[0]); !strings.HasSuffix(row, "50% · 768.0 KiB of 1.5 MiB") {
		t.Errorf("row = %q, want how far the step went", row)
	}
}

// A command that runs in steps shows its steps in place of its output, and once it succeeds every step ticked off
// under the title of what it did, with the one next step on a row Enter opens, named in the hints beside Esc.
func TestACommandInStepsEndsOnItsStepsAndTheNextStep(t *testing.T) {
	m := makingHome(t, eventsScript("0", ranAll...))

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
	m, _ := anApp(t, map[string]string{makingLine: eventsScript("0", started(filesStep))})
	p := making
	p.Next = nil
	m, _ = drive(m, plannedMsg{{Args: []string{"init"}, Progress: &p}})

	// Require Esc alone in the hints
	if last := screen(m)[len(screen(m))-1]; last != "esc back" {
		t.Errorf("hints = %q, want esc back", last)
	}
}

// The hint rule holds a done screen that offers a next step to naming Enter as opening it.
func TestTheHintRuleRequiresEnterBesideANextStep(t *testing.T) {
	m := makingHome(t, eventsScript("0", ranAll...))
	lines := screen(m)
	lost := append(slices.Clone(lines[:len(lines)-1]), "esc back")

	// Require the screen as it shows within the rule, and one without Enter breaking it
	if shown, without := hintBreaks(m, page{}, lines), hintBreaks(m, page{}, lost); len(shown) != 0 || len(without) == 0 {
		t.Errorf("breaks = %v as shown and %v without Enter, want none and one", shown, without)
	}
}

// Enter on the done screen of a command in steps runs the next step it offers.
func TestEnterRunsTheNextStepOfACommandInSteps(t *testing.T) {
	m := makingHome(t, eventsScript("0", ranAll...))

	m, _ = drive(m, enter)

	// Require the next step's output
	requireLines(t, m, "ran cage ide")
}

// A command in steps that fails marks the step it failed at as failed, leaves the steps after it pending, and shows
// its output below them.
func TestACommandInStepsThatFailsMarksTheStepItFailedAt(t *testing.T) {
	m := makingHome(t, eventsScript("3", plan, started(filesStep), settled(filesStep), started(vmStep)))

	// Require the step it failed at marked, the next one waiting, and the output below them
	requireLines(t, m, "Creating the o3s home "+fixture.HomeName, "  Write the home's files   ✓ done", "  Make the VM              ✗ failed", "  Start the host process   · pending", "", fixture.Message)
}

// lingerStep is the administrator's step that keeps the test's user's manager running from boot.
const lingerStep = "sudo loginctl enable-linger " + fixture.HostUser

// booting is the progress of a start at boot, which offers the administrator's step where the start waits.
var booting = menu.Progress{
	Title: fixture.Message,
	Done:  fixture.Message,
	Wait:  &menu.NextStep{Note: "lets the home start before anyone logs in", Command: menu.Command{Args: []string{"autostart", "enable"}, Terminal: true}},
}

// bootStep is the step the start at boot reports.
var bootStep = report.Planned{Key: "boot", Title: "Start at boot"}

// bootingLine is the command line that starts the home at boot, as the menu runs it.
const bootingLine = "autostart enable " + report.EventsFlag

// A step the command reports waiting ends waiting beside what it waits on, and the done screen offers the step the
// command named, Enter opening it.
func TestAStepTheCommandReportsWaitingOffersItsStep(t *testing.T) {
	waits := report.Event{Kind: report.WaitEvent, Key: bootStep.Key, Text: "the user's manager runs from login", Next: lingerStep}
	m, handed := anApp(t, map[string]string{bootingLine: eventsScript("0", started(bootStep), waits)})
	m.width = 100
	p := booting

	m, _ = drive(m, plannedMsg{{Args: []string{"autostart", "enable"}, Quiet: true, Progress: &p}})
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
	m, _ := anApp(t, map[string]string{bootingLine: eventsScript("0", started(bootStep))})
	p := booting

	m, _ = drive(m, plannedMsg{{Args: []string{"autostart", "enable"}, Quiet: true, Progress: &p}})

	// Require the step done and Esc alone
	requireLines(t, m, "  Start at boot   ✓ done", "esc back")
}

// The state rule holds a done screen the menu draws itself to showing no raw warning line.
func TestTheStateRuleTurnsAwayARawWarningOnTheStepsScreen(t *testing.T) {
	m := makingHome(t, eventsScript("0", ranAll...))
	lines := screen(m)
	warned := append(slices.Clone(lines[:len(lines)-1]), "warning: "+fixture.Message, lines[len(lines)-1])

	// Require the screen as it shows within the rule, and one with a raw warning breaking it
	if shown, with := stateBreaks(m, page{}, lines), stateBreaks(m, page{}, warned); len(shown) != 0 || len(with) == 0 {
		t.Errorf("breaks = %v as shown and %v with a warning, want none and one", shown, with)
	}
}

// The menu asks every command it captures to report its steps as events.
func TestTheMenuAsksEveryCapturedCommandForItsEvents(t *testing.T) {
	var got []string
	r := InProcess{Run: func(args []string, _ io.Reader, _, _ io.Writer) (string, error) {
		got = args
		return "", nil
	}}

	s := capture(r, []string{"firewall", "prune", "--yes"}, "")
	// Wait for the command's end
	for msg := range s {
		// Stop at the end
		if _, ended := msg.(endMsg); ended {
			break
		}
	}

	// Require the flag after the command's own arguments
	if want := []string{"firewall", "prune", "--yes", report.EventsFlag}; !slices.Equal(got, want) {
		t.Errorf("args = %v, want %v", got, want)
	}
}
