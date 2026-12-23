package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/goldentest"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/menu/menutest"
)

// walked follows one path of the menu on the screen, from the main menu to where it ends, handing every screen that
// asks to the check given, and hands back the app where the path ends with the commands it ran.
func walked(t *testing.T, h menu.Home, p menutest.Path, width, height int, check func(m model)) (model, [][]string) {
	t.Helper()
	m, ran := onHome(t, h, width, height)
	// Answer every question of the path on the screen
	for i, a := range p.Answers {
		// Stop where the screen asks another question than the path
		if m.state != asking || m.q.Key != a.Key {
			t.Fatalf("step %d asks %q in state %v, want %q, on:\n%s", i, m.q.Key, m.state, a.Key, strings.Join(screen(m), "\n"))
		}
		check(m)
		m = answer(t, m, a.Values)
	}
	// Check the question a stuck path ends at
	if p.Stuck {
		check(m)
	}
	return m, *ran
}

// Every path of the menu runs on the screen the way the model walks it: the screen asks the path's questions in
// turn, takes its answers by the keys a user presses, and runs the commands its plan names.
func TestEveryPathRunsOnTheScreen(t *testing.T) {
	// Walk every home
	for _, h := range menutest.Homes() {
		paths, err := menutest.Walk(h.Home)
		// Stop where the walk through the menu fails
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		// Walk every path of the home on the screen
		for i, p := range paths {
			t.Run(fmt.Sprintf("%s/%03d", h.Name, i), func(t *testing.T) {
				_, ran := walked(t, h.Home, p, usualWidth, usualHeight, func(model) {})

				// Require the commands of the path's plan
				if diff := cmp.Diff(commands(p.Plan), ran); diff != "" {
					t.Errorf("%s: commands (-want +got):\n%s", menutest.Line(p), diff)
				}
			})
		}
	}
}

// commands are the command lines a plan runs, its notes left out.
func commands(plan []menu.Command) [][]string {
	var out [][]string
	// Take every command that runs
	for _, c := range plan {
		// Take a command with arguments
		if len(c.Args) > 0 {
			out = append(out, c.Args)
		}
	}
	return out
}

// Every screen that asks a question shows the same as before, once per home it first shows in, each in a golden file
// of its own named by its screen, so a change of wording, order or layout shows in review and changes to different
// screens touch different files.
func TestEveryScreenShowsTheSameAsBefore(t *testing.T) {
	t.Setenv("HOME", fixture.UserHome)
	seen := map[string]bool{}
	screens := map[string]string{}

	// Collect the screens every home first shows
	for _, h := range menutest.Homes() {
		paths, err := menutest.Walk(h.Home)
		// Stop where the walk through the menu fails
		if err != nil {
			t.Fatalf("%s: %v", h.Name, err)
		}
		// Walk every path, keeping each screen the first time it shows
		for _, p := range paths {
			walked(t, h.Home, p, usualWidth, usualHeight, func(m model) {
				shown := strings.Join(screen(m), "\n")
				// Keep a screen once
				if !seen[shown] {
					seen[shown] = true
					screens[screenKey(h, m, screens)] = strings.TrimRight(shown, "\n") + "\n"
				}
			})
		}
	}

	goldentest.RequireEach(t, screens)
}

// screenKey names a screen by its home and its path the way the docs' map does, with the values the home holds in
// place of placeholders, by its trail beside where another screen of the same path came first, and by a number past
// that.
func screenKey(h menutest.Home, m model, taken map[string]string) string {
	asked := make([]menu.Question, len(m.answers))
	// Ask the question of every answer, which the path names by the ones that pick a dialog
	for i := range m.answers {
		asked[i], _ = menu.Next(h.Home, m.answers[:i])
	}
	key := h.Name + "/" + menu.Words{}.Screen(m.answers, asked, m.q)
	// Tell a screen of a path another screen took apart by its trail
	if _, isTaken := taken[key]; isTaken {
		key += "/@" + strings.Join(m.crumbs(), "/")
	}
	base := key
	// Number a screen whose trail another screen took too
	for n := 2; taken[key] != ""; n++ {
		key = fmt.Sprintf("%s-%d", base, n)
	}
	return key
}
