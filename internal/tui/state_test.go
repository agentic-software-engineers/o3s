package tui

import (
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// Every state has a symbol, so no state shows as its word alone.
func TestEveryStateHasASymbol(t *testing.T) {
	// Check every state
	for _, w := range status.All {
		// Report a state without a symbol
		if looks[w].symbol == "" {
			t.Errorf("state %q has no symbol", w)
		}
	}
}

// A state shows as its symbol and its word, so it reads the same without color.
func TestAStateShowsAsItsSymbolAndItsWord(t *testing.T) {
	shown := stripped(stateView(status.Waiting))

	// Require the symbol, then the word
	if shown != "! waiting" {
		t.Errorf("stateView(waiting) = %q, want %q", shown, "! waiting")
	}
}

// A cell shows its value, then its state.
func TestACellShowsItsValueThenItsState(t *testing.T) {
	shown := stripped(cellView(menu.Cell{Value: fixture.Secret, State: status.Set}))

	// Require the value, then the state's symbol and word
	if want := fixture.Secret + " ✓ set"; shown != want {
		t.Errorf("cellView = %q, want %q", shown, want)
	}
}

// An option shows its state after its note, set apart by a dot.
func TestAnOptionShowsItsStateAfterItsNote(t *testing.T) {
	shown := stripped(noteView(menu.Option{Note: fixture.Message, State: status.Running}))

	// Require the note, then the state
	if want := fixture.Message + " · ● running"; shown != want {
		t.Errorf("noteView = %q, want %q", shown, want)
	}
}

// An error reads in the color of a failed run, apart from a warning's.
func TestAnErrorReadsInTheColorOfAFailedRun(t *testing.T) {
	line := "error: " + fixture.Message

	shown := Colored(line)

	// Require the failure's color
	if want := looks[status.Failed].color.Render(line); shown != want || shown == warning.Render(line) {
		t.Errorf("Colored(%q) = %q, want %q", line, shown, want)
	}
}

// The spinner turns in the accent text of the screen's background.
func TestTheSpinnerTurnsInTheAccent(t *testing.T) {
	m := newModel(t.Context(), Config{Background: LightBackground})

	shown := m.working()

	// Require the frame in the accent text
	if want := accentText(false).Render(m.spin.Spinner.Frames[0]); !strings.HasPrefix(shown, want) {
		t.Errorf("working() = %q, want it to start with %q", shown, want)
	}
}

// A loading state turns the spinner in the accent beside its word.
func TestALoadingStateTurnsTheSpinnerBesideItsWord(t *testing.T) {
	m := newModel(t.Context(), Config{Background: LightBackground})
	m.state, m.q = asking, menu.Question{Kind: menu.Select, Title: fixture.Message, Facts: []menu.Fact{{Label: fixture.Message, State: status.Loading}}}
	m.field = newField(m.q, m.dark)

	content := strings.Join(m.page().content, "\n")

	// Require the spinner's frame in the accent, then the word
	if want := accentText(false).Render(strings.TrimSpace(m.spin.Spinner.Frames[0])) + " " + dim.Render("loading"); !strings.Contains(content, want) {
		t.Errorf("content = %q, want it to hold %q", content, want)
	}
}

// A screen that shows a loading state keeps the spinner turning.
func TestAScreenThatLoadsKeepsTheSpinnerTurning(t *testing.T) {
	m := newModel(t.Context(), Config{})
	m.state, m.q = asking, menu.Question{Kind: menu.Select, Title: fixture.Message, Facts: []menu.Fact{{Label: fixture.Message, State: status.Loading}}}
	m.field = newField(m.q, m.dark)

	next, cmd := m.Update(m.spin.Tick())

	// Require the next frame asked for
	if cmd == nil || next.(model).spin.View() == m.spin.View() {
		t.Errorf("spinner stopped on a loading screen")
	}
}

// A step in progress turns in the accent beside its own word, apart from a part of the stack that runs.
func TestAStepInProgressTurnsBesideItsWord(t *testing.T) {
	shown := stripped(stateView(status.Working))

	// Require the spinner's place, then the word in the accent's place
	if want := turningMark + " " + inAccent(string(status.Working)); shown != want {
		t.Errorf("stateView(working) = %q, want %q", shown, want)
	}
}

// A step in progress draws its spinner and its word in the accent text of the screen's background.
func TestAStepInProgressTakesTheAccentOfTheBackground(t *testing.T) {
	// Check a dark screen and a light one
	for _, dark := range []bool{true, false} {
		m := newModel(t.Context(), Config{})
		p := newProgress(making).started(menu.StepVM)
		m.dark, m.state, m.progress = dark, running, &p

		content := strings.Join(m.page().content, "\n")

		// Require the frame and the word, each in the accent text
		frame := accentText(dark).Render(strings.TrimSpace(m.spin.Spinner.Frames[0]))
		if want := frame + " " + accentText(dark).Render(string(status.Working)); !strings.Contains(content, want) {
			t.Errorf("content (dark %v) = %q, want it to hold %q", dark, content, want)
		}
	}
}

// A step yet to start shows as pending, dimmed apart from a secret that waits for its value.
func TestAStepYetToStartShowsAsPending(t *testing.T) {
	shown := stripped(stateView(status.Pending))

	// Require the dot, then the word
	if shown != "· pending" {
		t.Errorf("stateView(pending) = %q, want %q", shown, "· pending")
	}
}
