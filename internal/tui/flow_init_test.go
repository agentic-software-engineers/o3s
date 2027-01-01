package tui

import (
	"context"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// The title lines of the home view, inside a home with every part and outside one.
const (
	homeTitle    = "What now?   Home    Hosts    Secrets    Tools    Projects    Activity"
	outsideTitle = "What now?   Home    Secrets"
)

// renaming are the keys that edit the review's name to the fixture's home, from the action up to the name's row.
var renaming = append(append([]tea.Msg{up, up, enter, clearAll}, typed(fixture.HomeName)...), enter)

// init asks the home's isolation first, every choice with its needs and their states on rows of their own and the VM
// recommended, then goes straight to the review with the folder's name and the user's own start as its defaults, and
// Esc steps back through each.
func TestFlowInitGoesFromTheIsolationStraightToTheReview(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m = chosen(t, m, "init")

	// Require the isolations, each with its needs, and what the VM is directly under its row
	requireLines(t, m, "Which isolation does the home run in?", "❯ VM   recommended", "    The cage runs on a kernel of its own, inside the home's VM.", "    /dev/kvm          KVM open to you                ✓ ready", "    Service manager   your service manager answers   ✓ ready", "  Process", "    Docker Engine     29.9.3                         ✓ installed")

	m, _ = drive(m, enter)

	// Require the review, naming the home inside its VM with its isolation, its name and its start at boot on rows of their own
	requireLines(t, m, "Create the home?", "The home runs its cage inside its own VM.", "  Isolation       VM", "  Name            o3s", "  Start at boot   No", "", "❯ Create          makes the home", "↑/↓ move · c create · esc back")

	m, _ = drive(m, esc, esc)

	// Require the home view again
	requireLines(t, m, outsideTitle)
}

// The review's name asks for the home's name from the one it holds, and returns to the review on that row with the
// name given.
func TestFlowInitEditsTheNameFromTheReview(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys(enter, enter)...)

	m, _ = drive(m, up, up, enter)

	// Require the name, offered as the folder's
	requireLines(t, m, "What is the home called?", "The home goes by this name, which starts as this folder's name.", "❯ o3s")

	m, _ = drive(m, append([]tea.Msg{clearAll}, append(typed(fixture.HomeName), enter)...)...)

	// Require the review on the name's row with the name given
	requireLines(t, m, "Create the home?", "❯ Name            "+fixture.HomeName, "  Start at boot   No")
}

// The review's start at boot asks whether the home starts at boot, left at the user's own start, and returns to the
// review with the answer given.
func TestFlowInitEditsTheStartAtBootFromTheReview(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys(enter, enter)...)

	m, _ = drive(m, up, enter)

	// Require the start at boot, left to the user's own start
	requireLines(t, m, "Start the home at boot?", "The machine starts the home's cage once it boots, before anyone logs in.", "  1. Yes", "❯ 2. No")

	m, _ = drive(m, up, enter)

	// Require the review with the start at boot
	requireLines(t, m, "Create the home?", "❯ Start at boot   Yes")
}

// Where the review's isolation changes, init asks the isolation again from the one taken and returns to the review
// with the name and the start at boot as the user edited them.
func TestFlowInitReturnsToTheReviewFromAChangedPlace(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys(enter, enter)...)
	m, _ = drive(m, renaming...)
	m, _ = drive(m, down, enter, up, enter)

	m, _ = drive(m, up, up, enter, down, enter)

	// Require the review with the process, the name and the start at boot as they were
	requireLines(t, m, "Create the home?", "The home runs its cage on this machine's kernel.", "❯ Isolation       Process", "  Name            "+fixture.HomeName, "  Start at boot   Yes")
}

// init's trail stops at the row that makes the home on every screen, the review, the steps and the done screen included, and the home's name
// reads the same from the review to the done screen.
func TestFlowInitKeepsItsTrailAtInit(t *testing.T) {
	m, _ := onHome(t, homeNamed(t, "outside"), usualWidth, usualHeight)
	m, _ = drive(m, keys(enter, enter)...)
	m, _ = drive(m, renaming...)

	// Require the review on init's trail, naming the home on its row
	requireLines(t, m, "home / Home / Make a home", "Create the home?", "❯ Name            "+fixture.HomeName)

	m, _ = drive(m, keys("c")...)

	// Require the done screen on init's trail, naming the same home
	requireLines(t, m, "home / Home / Make a home", "Created the o3s home "+fixture.HomeName)
}

// Once init made a home the menu works on it: leaving the done screen, or coming back from the real terminal, lands on
// the new home's view, whether the menu opened there or at init.
func TestFlowInitGoesOnInTheNewHome(t *testing.T) {
	tests := []struct {
		name  string
		start menu.Answers
		keys  []tea.Msg
	}{
		{"in its VM, from the main menu", nil, keys(enter, enter, "c", esc)},
		{"in its VM, from o3s init", menu.Open("init"), keys(enter, "c", esc)},
		{"on this machine's kernel, from the main menu", nil, keys(enter, down, enter, "c")},
		{"on this machine's kernel, from o3s init", menu.Open("init"), keys(down, enter, "c")},
	}
	// Make a home in every place, from every way into init
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			at, made := homeNamed(t, "outside"), homeNamed(t, "running")
			m := appOn(t, Config{
				Home:  func(context.Context) menu.Home { return at },
				Pick:  func(string) { at = made },
				Start: tt.start,
				Runner: InProcess{
					Run:  func([]string, io.Reader, io.Writer, io.Writer) (string, error) { return "", nil },
					Exec: func(_ tea.ExecCommand, fn tea.ExecCallback) tea.Cmd { return func() tea.Msg { return fn(nil) } },
				},
			})
			m.width, m.height = usualWidth, usualHeight
			m, _ = settle(m, m.Init())

			m, _ = drive(m, tt.keys...)

			// Require the new home's view, which offers its cage
			requireLines(t, m, homeTitle)
			if _, offered := moveTo(m, "cage"); !offered {
				t.Errorf("the menu lacks the new home's cage:\n%s", strings.Join(screen(m), "\n"))
			}
		})
	}
}
