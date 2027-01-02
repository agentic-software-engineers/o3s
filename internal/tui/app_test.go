package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// appOn is the app on the configuration, reading its home within the test's context.
func appOn(t *testing.T, cfg Config) model {
	t.Helper()
	return newModel(cfg, func() menu.Home { return cfg.Home(t.Context()) })
}

// stripped is a view stripped of its colors.
func stripped(s string) string {
	return ansi.Strip(s)
}

// settle runs every command the app hands back, a batch's commands each in turn, feeding each message in until the
// app is quiet, and reports whether it quit. It leaves the messages a timer sends unfed, a view's next ask for its rows
// and a spinner's next frame, which a test sends itself where it needs one.
func settle(m model, cmd tea.Cmd) (model, bool) {
	cmds := []tea.Cmd{cmd}
	// Run commands until the queue is empty
	for len(cmds) > 0 {
		next := cmds[0]
		cmds = cmds[1:]
		// Pass over an empty command
		if next == nil {
			continue
		}
		// Follow what the command hands back
		switch msg := next().(type) {
		case tea.QuitMsg:
			return m, true
		case tea.BatchMsg:
			cmds = append(cmds, msg...)
		case refreshMsg, spinner.TickMsg:
		default:
			updated, more := m.Update(msg)
			m = updated.(model)
			cmds = append(cmds, more)
		}
	}
	return m, false
}

// instantTick is a clock whose timers end at once, at the fixture's time, so a test waits on no real timer.
func instantTick(_ time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
	return func() tea.Msg { return fn(fixture.Now) }
}

// anApp is the app on a home, running each command as a shell line that echoes it, or the script given for it.
func anApp(t *testing.T, scripts map[string]string) (model, *[]string) {
	t.Helper()
	var handed []string
	m := appOn(t, Config{
		Home: func(context.Context) menu.Home { return menu.Home{Dir: fixture.HomeDir, Exists: true} },
		Runner: Process{Command: func(args []string) *exec.Cmd {
			line := strings.Join(args, " ")
			script, ok := scripts[line]
			// Echo a command lacking its own script
			if !ok {
				script = "echo ran " + line
			}
			return exec.CommandContext(t.Context(), "sh", "-c", script)
		}, Exec: func(cmd *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
			handed = append(handed, strings.Join(cmd.Args[4:], " "))
			return func() tea.Msg { return fn(nil) }
		}},
		Tick: instantTick,
	})
	m.width, m.height = usualWidth, usualHeight
	m, _ = settle(m, m.Init())
	return m, &handed
}

// drive presses keys on the app, settling after each, and reports whether it quit.
func drive(m model, msgs ...tea.Msg) (model, bool) {
	quit := false
	// Note the keys where a test records them
	if pressed != nil {
		*pressed = append(*pressed, msgs...)
	}
	// Press every key and settle
	for _, msg := range msgs {
		next, cmd := m.Update(msg)
		m, quit = settle(next.(model), cmd)
		// Stop once the app left
		if quit {
			break
		}
	}
	return m, quit
}

// allowLine is the command line allowing the fixture host on the HTTPS port for good ends in.
var allowLine = "firewall add " + fixture.Host + " --port " + port + " --yes"

// allowing allows the fixture host on the HTTPS port for good, from the home view to the review.
func allowing(t *testing.T, m model) model {
	t.Helper()
	m, _ = drive(inGroup(t, m, "firewall"), keys(enter, fixture.Host, enter, "1", "1", "1")...)
	return m
}

// A dialog runs its command inside the app, shows the output and its success, and Enter goes back to the group's view.
func TestAppRunsADialogAndGoesBackToTheGroup(t *testing.T) {
	m, _ := anApp(t, nil)

	ran, _ := drive(allowing(t, m), enter)
	back, _ := drive(ran, enter)

	view := stripped(ran.View().Content)
	// Require the command line, its output, its success and the way back
	for _, want := range []string{"$ o3s " + allowLine, "ran " + allowLine, "✓ done", "\nesc back"} {
		// Report a part the screen lacks
		if ran.state != done || !strings.Contains(view, want) {
			t.Errorf("after the dialog, state %v, view lacks %q:\n%s", ran.state, want, view)
		}
	}
	// Require the firewall's view again
	if back.state != asking || back.q.Key != "view" || len(back.answers) != 1 {
		t.Errorf("after enter = state %v on %q with %d answers, want the firewall's view", back.state, back.q.Key, len(back.answers))
	}
}

// Esc steps back one question and offers the answer given there.
func TestAppStepsBackWithTheAnswer(t *testing.T) {
	m, _ := anApp(t, nil)

	m, _ = drive(inGroup(t, m, "firewall"), keys(enter, fixture.Host, enter, esc)...)

	// Require the hosts question again, holding the host typed
	if view := stripped(m.field.View(usualWidth, usualHeight)); m.q.Key != "hosts" || !strings.Contains(view, "❯ "+fixture.Host) {
		t.Errorf("after esc = %q, view:\n%s", m.q.Key, view)
	}
	// Require the trail free of the host
	if strings.Join(m.crumbs(), " / ") != "firewall / Allowed / Allow a host" {
		t.Errorf("trail = %q, want firewall / Allowed / Allow a host", strings.Join(m.crumbs(), " / "))
	}
}

// Esc on the home view and Ctrl+C anywhere leave.
func TestEscAndCtrlCLeaveTheApp(t *testing.T) {
	m, _ := anApp(t, nil)

	_, escQuit := drive(m, esc)
	_, ctrlQuit := drive(inGroup(t, m, "firewall"), ctrlC)

	// Require both to leave
	if !escQuit || !ctrlQuit {
		t.Errorf("esc quit %v, ctrl+c quit %v, want both", escQuit, ctrlQuit)
	}
}

// A menu opened at a group's view leaves on Esc there, and goes back to that view after a dialog.
func TestAppOpenedAtAGroupStaysThere(t *testing.T) {
	m, _ := anApp(t, nil)
	m.cfg.Start = menu.Open("firewall")
	m, _ = settle(m, m.Init())

	ran, _ := drive(m, keys(enter, fixture.Host, enter, "1", "1", "1", enter)...)
	back, _ := drive(ran, enter)
	_, quit := drive(back, esc)

	// Require the dialog run from the firewall's view
	if ran.state != done || !strings.Contains(stripped(ran.View().Content), "ran "+allowLine) {
		t.Errorf("after the dialog, state %v, view:\n%s", ran.state, stripped(ran.View().Content))
	}
	// Require the firewall's view again, and Esc there to leave
	if back.q.Key != "view" || !quit {
		t.Errorf("after enter on %q, esc quit %v, want the firewall's view and leaving", back.q.Key, quit)
	}
}

// Esc on a review steps back to the question before it, every command held back.
func TestAppStepsBackFromAReview(t *testing.T) {
	m, _ := anApp(t, nil)

	m, _ = drive(allowing(t, m), esc)

	// Require the secret's question again, every command held back
	if view := stripped(m.View().Content); m.state != asking || m.q.Key != "secret" || strings.Contains(view, "$ o3s") {
		t.Errorf("state %v on %q, view:\n%s", m.state, m.q.Key, view)
	}
}

// Quiet commands that succeed show the view they changed, at the row they name, their output hidden.
func TestAppShowsTheViewAfterQuietCommands(t *testing.T) {
	m, _ := anApp(t, nil)
	m.read = func() menu.Home {
		return menu.Home{Dir: fixture.HomeDir, Exists: true, Installed: []menu.Installed{{Package: fixture.Store + "/" + fixture.Feature, Tag: fixture.Major}, {Package: fixture.Store + "/" + fixture.OtherFeature, Tag: fixture.Major}}}
	}
	m, _ = settle(m, m.Init())

	m, _ = drive(inGroup(t, m, "feature"), keys(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl}, enter)...)

	// Require the feature view again, skipping the result screen
	if m.state != asking || m.q.Key != "view" {
		t.Errorf("after the move, state %v on %q, want the feature view", m.state, m.q.Key)
	}
}

// A failing command stops the dialog and names how it failed.
func TestAppShowsAFailure(t *testing.T) {
	m, _ := anApp(t, map[string]string{allowLine: "echo boom; exit 3"})

	m, _ = drive(allowing(t, m), enter)

	view := stripped(m.View().Content)
	// Require the output, the failure and its reason
	if !m.failed || !strings.Contains(view, "boom") || !strings.Contains(view, "error: exit status 3") || !strings.Contains(view, "✗ failed") {
		t.Errorf("failed %v, view:\n%s", m.failed, view)
	}
}

// A command on the real terminal that fails leaves its own reason in the menu, which outlasts the terminal it printed on.
func TestAppKeepsTheReasonOfAFailureOnTheTerminal(t *testing.T) {
	m, _ := anApp(t, nil)
	process, _ := m.cfg.Runner.(Process)
	process.Exec = func(cmd *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		// Write the reason where the command is told to, as o3s does
		for _, kv := range cmd.Env {
			// Write into the file the menu named
			if file, ok := strings.CutPrefix(kv, "O3S_ERROR_FILE="); ok {
				_ = os.WriteFile(file, []byte("error: the cage needs AppArmor\n"), 0o600)
			}
		}
		return func() tea.Msg { return fn(errors.New("exit status 1")) }
	}
	m.cfg.Runner = process

	m = chosen(t, inGroup(t, m, "cage"), "shell")

	view := stripped(m.View().Content)
	// Require the command's own reason
	if !m.failed || !strings.Contains(view, "error: the cage needs AppArmor") || strings.Contains(view, "exit status 1") {
		t.Errorf("failed %v, view:\n%s", m.failed, view)
	}
}

// A captured command that names its own error shows that error alone.
func TestAppNamesACapturedErrorOnce(t *testing.T) {
	m, _ := anApp(t, map[string]string{allowLine: "echo 'error: boom'; exit 3"})

	m, _ = drive(allowing(t, m), enter)

	view := stripped(m.View().Content)
	// Require the command's own error alone
	if !m.failed || !strings.Contains(view, "error: boom") || strings.Contains(view, "exit status 3") {
		t.Errorf("failed %v, view:\n%s", m.failed, view)
	}
}

// A command that needs the real terminal gets it, and the app carries on after it.
func TestAppHandsTheTerminalToTheShell(t *testing.T) {
	m, handed := anApp(t, nil)

	m = chosen(t, inGroup(t, m, "cage"), "shell")

	// Require the shell handed the terminal, and the cage's view again once it ends
	if len(*handed) != 1 || !strings.HasSuffix((*handed)[0], "cage shell") || m.state != asking || m.q.Key != "view" {
		t.Errorf("handed %v, state %v on %q, want cage shell and the cage's view", *handed, m.state, m.q.Key)
	}
}

// A trail wider than the screen keeps its end in view, cut at its start.
func TestAppKeepsTheEndOfALongTrail(t *testing.T) {
	m, _ := anApp(t, nil)
	m.width = narrow

	m, _ = drive(inGroup(t, m, "firewall"), enter)

	row := strings.Split(stripped(m.View().Content), "\n")[len(wordmark)-1]
	trail := besideWordmark([]string{row})[0]
	// Require the trail within the width, its start cut and its end, the action, in view
	if ansi.StringWidth(row) > narrow || !strings.HasPrefix(trail, "…") || !strings.HasSuffix(trail, "Allow a host") {
		t.Errorf("trail = %q, want its end within %d columns", trail, narrow)
	}
}

// A command line shows as a shell takes it: a value with a space quoted, and a flag held to its value where it breaks.
func TestEchoedQuotesAndHoldsFlagsToTheirValues(t *testing.T) {
	got := echoed([]string{"firewall", "add", "bad host!", "--port", port})

	// Require the value quoted and the flag held to its value
	if want := "firewall add 'bad host!' --port" + nonBreakingSpace + port; got != want {
		t.Errorf("echoed() = %q, want %q", got, want)
	}
	// Require the flag and its value on one line however narrow the screen
	if lines := wrapped(got, len("firewall add 'bad host!' --port")); !strings.HasSuffix(lines[len(lines)-1], "--port 443") {
		t.Errorf("wrapped() = %q, want --port 443 on one line", lines)
	}
}

// Every kind of question shows what it explains above it, a long line broken at its words.
func TestAppShowsTheExplanationOfEveryQuestion(t *testing.T) {
	note := "Channel (lts|latest), a release line (major or major.minor) or an exact version to install"
	// Ask every kind of question
	for _, kind := range []menu.Kind{menu.Input, menu.Select, menu.Confirm} {
		q := menu.Question{Key: "k", Kind: kind, Title: "node version", Options: []menu.Option{{Value: "lts"}}, Default: []string{"lts"}, Preview: []string{note}}
		m := model{width: narrow, height: usualHeight, state: asking, q: q, field: newField(q, true)}

		view := stripped(m.View().Content)

		// Require every word of the explanation, with each line within the width
		for word := range strings.FieldsSeq(note) {
			// Report a word the screen lost
			if !strings.Contains(view, word) {
				t.Errorf("kind %v lacks %q:\n%s", kind, word, view)
			}
		}
		// Require the explanation once
		if n := strings.Count(view, "Channel"); n != 1 {
			t.Errorf("kind %v shows the explanation %d times:\n%s", kind, n, view)
		}
	}
}

// A menu takes its size from the terminal's first report.
func TestAppTakesItsSizeFromTheTerminal(t *testing.T) {
	m, _ := anApp(t, nil)
	m.width, m.height = 0, 0

	next, _ := m.Update(tea.WindowSizeMsg{Width: narrow, Height: usualHeight})
	m = next.(model)

	// Require the size the terminal reported
	if m.width != narrow || m.height != usualHeight {
		t.Errorf("size = %dx%d, want %dx%d", m.width, m.height, narrow, usualHeight)
	}
}

// aLongConfirmation is a confirmation whose preview runs longer than a usual screen, summed up beside the question.
func aLongConfirmation() model {
	var preview []string
	// Fill the preview past a usual screen
	for i := range 30 {
		preview = append(preview, fmt.Sprintf("  + line %02d", i))
	}
	q := menu.Question{Key: "apply", Kind: menu.Confirm, Title: "Apply?", Preview: preview, Summary: "Adds 4 features with 9 hosts"}
	return model{width: usualWidth, height: usualHeight, state: asking, q: q, field: newField(q, true)}
}

// A confirmation keeps its summary, its question and its answers in view however long its preview runs.
func TestAppKeepsALongConfirmationInView(t *testing.T) {
	m := aLongConfirmation()

	view := stripped(m.View().Content)

	// Require the summary, the question, the answers and the way to see the rest
	for _, want := range []string{"Adds 4 features with 9 hosts", "Apply?", "Yes", "No", "pgup/pgdn scroll", "line 00"} {
		// Report a part out of view
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
	// Require the screen's height to hold it all
	if n := strings.Count(view, "\n") + 1; n > usualHeight {
		t.Errorf("view holds %d lines, want at most %d:\n%s", n, usualHeight, view)
	}
}

// Paging down shows the later lines of a long preview, with the question still in view.
func TestAppPagesThroughALongPreview(t *testing.T) {
	m := aLongConfirmation()

	paged, _ := drive(m, tea.KeyPressMsg{Code: tea.KeyPgDown}, tea.KeyPressMsg{Code: tea.KeyPgDown})

	view := stripped(paged.View().Content)
	// Require the last lines and the question in view
	if !strings.Contains(view, "line 29") || !strings.Contains(view, "Apply?") {
		t.Errorf("after pgdn, view:\n%s", view)
	}
}

// The header names a home in the user's own folder by that folder, and a home whose VM a driver runs by its name.
func TestAppHeaderNamesTheHome(t *testing.T) {
	t.Setenv("HOME", fixture.UserHome)
	headers := map[string]menu.Home{"~/o3s": {Name: homes.Default, Dir: fixture.HomeDir}, "home o3s": {Name: homes.Default}}

	// Draw the header of every home
	for want, h := range headers {
		m := model{width: usualWidth, height: usualHeight, home: h}

		top := screen(m)[1]

		// Require the header that names the home
		if top != want {
			t.Errorf("header of %+v = %q, want %q", h, top, want)
		}
	}
}

// A preview that fits shows whole, free of the way to scroll it.
func TestAppShowsAShortPreviewWhole(t *testing.T) {
	q := menu.Question{Key: "apply", Kind: menu.Confirm, Title: "Apply?", Preview: []string{"  + line 00", "  + line 01"}, Summary: "Adds 1 feature"}
	m := model{width: usualWidth, height: usualHeight, state: asking, q: q, field: newField(q, true)}

	view := stripped(m.View().Content)

	// Require every line and the summary, the whole preview in view
	if !strings.Contains(view, "line 01") || !strings.Contains(view, "Adds 1 feature") || strings.Contains(view, "pgup/pgdn") {
		t.Errorf("view:\n%s", view)
	}
}

// A command that redraws its line, as a progress bar does, shows the line's last state alone, the lines around it
// kept.
func TestAppRedrawsALineTheCommandRedraws(t *testing.T) {
	m, _ := anApp(t, map[string]string{allowLine: `printf 'before\n10%%\r50%%\r100%%\nafter\n'`})

	m, _ = drive(allowing(t, m), enter)

	var trimmed []string
	// Take every line stripped of the padding the pane fills it to the width with
	for line := range strings.SplitSeq(stripped(m.View().Content), "\n") {
		trimmed = append(trimmed, strings.TrimRight(line, " "))
	}
	view := strings.Join(trimmed, "\n")
	// Require the bar's last state between the lines around it, its earlier states gone
	if !strings.Contains(view, "before\n100%\nafter") || strings.Contains(view, "50%") {
		t.Errorf("view:\n%s", view)
	}
}

// A run longer than the screen draws its output in the room the frame counts for the hints it shows, from its first
// line through the end of the run, at every width, so the screen holds the terminal's height exactly.
func TestARunLongerThanTheScreenFitsItsRoom(t *testing.T) {
	// Run at every width, the hints breaking onto two lines at the narrow one
	for _, width := range []int{narrow, usualWidth} {
		m, _ := anApp(t, nil)
		m = allowing(t, m)
		next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: usualHeight})
		next, _ = next.(model).Update(plannedMsg{{Args: strings.Fields(allowLine)}})
		m = next.(model)
		fits(t, width, "start", m)
		// Add the output line by line, past the screen's height
		for i := range usualHeight * 2 {
			next, _ = m.Update(lineMsg{text: fmt.Sprintf("line %d", i)})
			m = next.(model)
			fits(t, width, fmt.Sprintf("line %d", i), m)
		}
		next, _ = m.Update(endMsg{})
		fits(t, width, "end", next.(model))
	}
}

// Every screen of a run names the keys that move and page exactly where the output on it pages: a run's output and
// the output of a change in steps that failed, while the steps of a change under way, of one that offers its next
// step and of one that finished hide the output and name no paging, at every width.
func TestTheHintsNamePagingWhereTheOutputPages(t *testing.T) {
	ended := making
	ended.Next = nil
	phases := map[string]func(m *model){
		"run":            func(m *model) { m.state, m.shown = running, true },
		"run done":       func(m *model) { m.state, m.shown = done, true },
		"steps running":  func(m *model) { p := newProgress(making); m.state, m.progress = running, &p },
		"steps offering": func(m *model) { p := newProgress(making); p.finished = true; m.state, m.progress = done, &p },
		"steps finished": func(m *model) { p := newProgress(ended); p.finished = true; m.state, m.progress = done, &p },
		"steps failed":   func(m *model) { p := newProgress(making); p.failed = true; m.state, m.progress = done, &p },
	}
	// Draw every phase at every width, with output past the screen's height
	for _, width := range []int{narrow, usualWidth} {
		// Draw every phase of a run
		for name, phase := range phases {
			m, _ := anApp(t, nil)
			m.width, m.height = width, usualHeight
			phase(&m)
			// Add the output past the screen's height
			for i := range usualHeight * 2 {
				m.out.add(fmt.Sprintf("line %d", i))
			}

			p, lines := drawnPage(m)
			breaks := pagingBreaks(m, p, lines)

			// Require the hints to name the paging keys exactly where the output pages
			if len(breaks) > 0 {
				t.Errorf("width %d, %s: %v:\n%s", width, name, breaks, strings.Join(lines, "\n"))
			}
		}
	}
}

// fits requires the screen to hold the terminal's height and its content to fit the room the frame counts for the
// keys it shows.
func fits(t *testing.T, width int, at string, m model) {
	t.Helper()
	p := m.page()
	room := m.frame().room(p, p.keys)
	shown := strings.Count(strings.Join(p.content, "\n"), "\n") + 1
	lines := strings.Count(m.View().Content, "\n") + 1
	// Require the content within its room and the screen at the terminal's height
	if shown > room || lines != m.height {
		t.Errorf("width %d, %s: %d content lines in a room of %d, %d screen lines, want at most %d and %d:\n%s", width, at, shown, room, lines, room, m.height, stripped(m.View().Content))
	}
}

// slowStore is a store whose catalog comes in once it is told to, offering one feature.
type slowStore struct{ ready *bool }

// Catalog lists the store's one feature.
func (s slowStore) Catalog(string) ([]menu.Offer, error) {
	return []menu.Offer{{ID: fixture.Feature}}, nil
}

// Peek lists the feature once the catalog came in.
func (s slowStore) Peek(store string) ([]menu.Offer, bool, error) {
	catalog, err := s.Catalog(store)
	return catalog, *s.ready, err
}

// Add shows an empty list of what a feature brings.
func (slowStore) Add(string) (menu.Preview, error) { return menu.Preview{}, nil }

// Remove shows an empty list of what leaves.
func (slowStore) Remove(string) (menu.Preview, error) { return menu.Preview{}, nil }

// Updates shows an empty list of what is newer.
func (slowStore) Updates() ([]menu.Update, error) { return nil, nil }

// Release names no newer cli.
func (slowStore) Release() (menu.Update, bool) { return menu.Update{}, true }

// A view waiting for rows waits for its next ask on the clock the caller hands the app.
func TestAViewWaitingForRowsWaitsOnTheAppsClock(t *testing.T) {
	ready := false
	var waited []time.Duration
	m, _ := anApp(t, nil)
	m.read = func() menu.Home {
		return menu.Home{Dir: fixture.HomeDir, Exists: true, Stores: []string{fixture.Store}, Lookup: slowStore{ready: &ready}}
	}
	m.cfg.Tick = func(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
		waited = append(waited, d)
		return instantTick(d, fn)
	}

	m, _ = settle(m, m.Init())
	drive(toTab(t, m, m.field.(view), "Tools"), keys("d")...)

	// Require one wait for the next ask, as long as the app waits between asks
	if diff := cmp.Diff([]time.Duration{refreshEvery}, waited); diff != "" {
		t.Errorf("waits on the clock (-want +got):\n%s", diff)
	}
}

// A view waiting for rows asks again at the tab the user is on, and shows the rows once they come in.
func TestAppFillsInAViewAsItsRowsComeIn(t *testing.T) {
	ready := false
	m, _ := anApp(t, nil)
	m.read = func() menu.Home {
		return menu.Home{Dir: fixture.HomeDir, Exists: true, Stores: []string{fixture.Store}, Lookup: slowStore{ready: &ready}}
	}
	m, _ = settle(m, m.Init())
	m, _ = drive(inGroup(t, m, "feature"), right)

	waiting := stripped(m.View().Content)
	ready = true
	next, cmd := m.Update(refreshMsg{})
	m, _ = settle(next.(model), cmd)

	// Require the loading line while the store answers
	if !strings.Contains(waiting, "Loading the stores' features…") {
		t.Errorf("waiting view:\n%s", waiting)
	}
	// Require the feature on the Discover tab the user stayed on
	if view := stripped(m.View().Content); !strings.Contains(view, fixture.Feature) || !strings.Contains(view, "Every feature the stores offer") {
		t.Errorf("view after the store answered:\n%s", view)
	}
}

// twoStores is a store that answers at once with enough features to search, beside one whose catalog comes in once it
// is told to.
type twoStores struct {
	slowStore
}

// Peek lists the features of the store that answers at once, and the slow store's once its catalog came in.
func (s twoStores) Peek(store string) ([]menu.Offer, bool, error) {
	// Hand the slow store's catalog over once it came in
	if store == fixture.NestedStore {
		return []menu.Offer{{ID: "late"}}, *s.ready, nil
	}
	var offers []menu.Offer
	// Offer enough features to need search
	for i := range searchRows {
		offers = append(offers, menu.Offer{ID: fmt.Sprintf("feature-%02d", i)})
	}
	return offers, true, nil
}

// The marks and the search the user leaves on the Discover tab stay once a slow store's rows come in.
func TestAViewKeepsMarksAndSearchAsItsRowsComeIn(t *testing.T) {
	ready := false
	m, _ := anApp(t, nil)
	m.read = func() menu.Home {
		return menu.Home{Dir: fixture.HomeDir, Exists: true, Stores: []string{fixture.Store, fixture.NestedStore}, Lookup: twoStores{slowStore{ready: &ready}}}
	}
	m, _ = settle(m, m.Init())
	m, _ = drive(inGroup(t, m, "feature"), right, space)
	m, _ = drive(m, keys("/", "feature-0")...)
	marked, filter := slices.Clone(listOf(m.field).marked()), listOf(m.field).filter

	ready = true
	next, cmd := m.Update(refreshMsg{})
	m, _ = settle(next.(model), cmd)

	// Require the mark and the search as the user left them
	if got := listOf(m.field); len(marked) == 0 || !slices.Equal(got.marked(), marked) || got.filter != filter || filter == "" {
		t.Errorf("after the rows came in: marks %q, search %q, want %q and %q", got.marked(), got.filter, marked, filter)
	}
}

// Commands that replace the binary end the menu once they succeed, naming the group whose view the new binary opens
// at, and a failing one keeps the menu with its failure.
func TestAppLeavesForTheNewBinary(t *testing.T) {
	updating := func(script string) (model, bool) {
		m, _ := anApp(t, map[string]string{"update": script})
		m.read = func() menu.Home { return menu.Home{Dir: fixture.HomeDir, Exists: true} }
		m.answers = menu.Answers{}.With("do", []string{"update"})
		next, cmd := m.Update(plannedMsg{{Args: []string{"update"}, Restart: true}})
		return settle(next.(model), cmd)
	}

	m, quit := updating("true")

	// Require the app gone, opening the update's view again
	if !quit || !cmp.Equal([]string{"update"}, m.reopen) {
		t.Errorf("quit %v, reopen %v, want the update's view", quit, m.reopen)
	}

	m, quit = updating("exit 3")

	// Require the failure in the menu, with the reopen left empty
	if quit || m.reopen != nil || !strings.Contains(stripped(m.View().Content), "✗ failed") {
		t.Errorf("quit %v, reopen %v, view:\n%s", quit, m.reopen, stripped(m.View().Content))
	}
}

// A menu resumed at a group's view keeps the home view behind it, so Esc steps back instead of leaving.
func TestAppResumesWithTheMainMenuBehind(t *testing.T) {
	m, _ := anApp(t, nil)
	m.cfg.Resume = menu.Open("firewall")
	m.resume = m.cfg.Resume
	m, _ = settle(m, m.Init())

	back, quit := drive(m, esc)

	// Require the group's view first, then the home view on Esc
	if m.q.Key != "view" || quit || back.q.Key != "do" {
		t.Errorf("opened on %q, after esc quit %v on %q, want the view then the main menu", m.q.Key, quit, back.q.Key)
	}
}

// A change opens the last view the dialog answered again, at its row: an option's own view after an edit, and the
// group's view after a new order.
func TestAppReopensTheViewAChangeCameFrom(t *testing.T) {
	pkg := fixture.Store + "/" + fixture.Feature
	tests := []struct {
		name    string
		answers menu.Answers
		kinds   []menu.Kind
		group   menu.Answers
		place   []string
	}{
		{
			"an option's edit",
			menu.Answers{}.With("do", []string{"feature"}).With("view", []string{"Installed", pkg}).With("action", []string{"configure"}).With("options", []string{"Options", "debug"}).With("option:debug", []string{"true"}),
			[]menu.Kind{menu.Select, menu.View, menu.Select, menu.View, menu.Select},
			menu.Answers{}.With("do", []string{"feature"}).With("view", []string{"Installed", pkg}).With("action", []string{"configure"}),
			[]string{"Options", "debug"},
		},
		{
			"a group's action",
			menu.Answers{}.With("do", []string{"cage"}).With("action", []string{"stop"}),
			[]menu.Kind{menu.Select, menu.Select},
			menu.Answers{}.With("do", []string{"cage"}),
			[]string{"stop"},
		},
		{
			"a new order",
			menu.Answers{}.With("do", []string{"feature"}).With("view", []string{"Installed", menu.Order, pkg, pkg}),
			[]menu.Kind{menu.Select, menu.View},
			menu.Answers{}.With("do", []string{"feature"}),
			[]string{"Installed", pkg},
		},
	}
	// Check every change
	for _, tt := range tests {
		m := model{answers: tt.answers}
		// Take every kind as the step the dialog took
		for _, k := range tt.kinds {
			m.steps = append(m.steps, step{kind: k})
		}

		group, place := m.group(), m.place()

		// Require the view and the row the change came from
		if !cmp.Equal(tt.group, group) || !cmp.Equal(tt.place, place) {
			t.Errorf("%s: group %v at %v, want %v at %v", tt.name, group, place, tt.group, tt.place)
		}
	}
}

// A tab of marks shows in the trail by what the marks change against the ones it started with, and by how many are
// marked where it started empty or they stay as they started.
func TestCrumbNamesWhatMarksChange(t *testing.T) {
	tool, other := fixture.Store+"/"+fixture.Feature, fixture.Store+"/"+fixture.OtherFeature
	rows := []menu.Option{{Value: tool}, {Value: other}, {Value: fixture.ThirdFeature}}
	tests := []struct {
		marked []string
		values []string
		want   string
	}{
		{[]string{tool}, []string{tool, other}, "Discover / marks 1"},
		{[]string{tool, other}, []string{fixture.ThirdFeature}, "Discover / marks 1, unmarks 2"},
		{[]string{tool, other}, []string{tool, other}, "Discover / 2 marked"},
		{nil, []string{tool, other}, "Discover / 2 marked"},
	}
	// Check every change of marks
	for _, tt := range tests {
		q := menu.Question{Kind: menu.View, Tabs: []menu.Tab{{Name: "Discover", Multi: true, Options: rows, Marked: tt.marked}, {Name: "Stores"}}}

		got := crumb(q, append([]string{"Discover"}, tt.values...))

		// Report a crumb that names the change otherwise
		if got != tt.want {
			t.Errorf("crumb(%v from %v) = %q, want %q", tt.values, tt.marked, got, tt.want)
		}
	}
}

// While the app works with its result still to come, the screen says so with a spinner, and a run with output shows it.
func TestAppShowsThatItWorks(t *testing.T) {
	tests := []struct {
		name    string
		state   state
		shown   bool
		working bool
	}{
		{"reading and asking", loading, false, true},
		{"quiet commands", running, false, true},
		{"commands with output", running, true, false},
	}
	// Check every state the app works in
	for _, tt := range tests {
		m := appOn(t, Config{})
		m.width, m.height, m.state, m.shown = usualWidth, usualHeight, tt.state, tt.shown

		view := stripped(m.View().Content)

		// Report a screen that shows the work otherwise
		if strings.Contains(view, "Working…") != tt.working {
			t.Errorf("%s: view =\n%s", tt.name, view)
		}
	}
}

// The spinner turns while the app works and stops once the app asks again.
func TestAppTurnsTheSpinnerWhileItWorks(t *testing.T) {
	m := appOn(t, Config{})
	tick := m.spin.Tick()

	m.state = loading
	_, working := m.Update(tick)
	m.state = asking
	_, asking := m.Update(tick)

	// Require a next frame while working and a halt to frames once asking
	if working == nil || asking != nil {
		t.Errorf("next frame while working %v, while asking %v, want one and none", working != nil, asking != nil)
	}
}

// onBackground is the app on a home with the background the caller names, after the messages arrive, asking for the
// host to allow.
func onBackground(t *testing.T, bg Background, msgs ...tea.Msg) model {
	t.Helper()
	m := appOn(t, Config{Home: func(context.Context) menu.Home { return menu.Home{Dir: fixture.HomeDir, Exists: true} }, Background: bg})
	m.width, m.height = usualWidth, usualHeight
	m, _ = settle(m, m.Init())
	m, _ = drive(m, msgs...)
	m, _ = drive(toTab(t, m, m.field.(view), "Hosts"), enter)
	return m
}

// An app the caller names a light background for asks on it, and an app left to the terminal follows the background
// the terminal names, for the field it shows and the ones after.
func TestAppDrawsOnTheBackgroundItIsGiven(t *testing.T) {
	light := lipgloss.Color("0")

	named := onBackground(t, LightBackground)
	told := onBackground(t, TerminalBackground, tea.BackgroundColorMsg{Color: color.White})

	// Require dark ink for both on the light background
	if diff := cmp.Diff([][]color.Color{{light, light}, {light, light}}, [][]color.Color{ink(named.field), ink(told.field)}); diff != "" {
		t.Errorf("ink named light, told white (-want +got):\n%s", diff)
	}
}

// The app runs on the input, the output and the size the caller hands it, as a page that embeds it does.
func TestAppRunsOnTheProgramTheCallerHandsIt(t *testing.T) {
	var out bytes.Buffer
	cfg := Config{
		Home:       func(context.Context) menu.Home { return menu.Home{Dir: fixture.HomeDir, Exists: true} },
		Background: DarkBackground,
		Options:    []tea.ProgramOption{tea.WithInput(strings.NewReader("\x03")), tea.WithOutput(&out), tea.WithWindowSize(usualWidth, usualHeight)},
	}

	_, err := Run(t.Context(), cfg)

	// Require a clean leave on ctrl+c from the input, the frame drawn to the output with the trail every screen shows
	if err != nil || !strings.Contains(stripped(out.String()), home) {
		t.Errorf("Run() = %v, output:\n%q\nwant a clean leave and the menu drawn", err, out.String())
	}
}

// The app hands back only once the reading of the home it started is over, so nothing it read runs on after it.
func TestAppWaitsForItsReadingOfTheHome(t *testing.T) {
	in, typed := io.Pipe()
	reading := make(chan struct{})
	var read atomic.Bool
	cfg := Config{
		Home: func(context.Context) menu.Home {
			close(reading)
			time.Sleep(100 * time.Millisecond)
			read.Store(true)
			return menu.Home{Dir: fixture.HomeDir, Exists: true}
		},
		Options: []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(io.Discard), tea.WithWindowSize(usualWidth, usualHeight)},
	}
	go func() {
		<-reading
		_, _ = typed.Write([]byte("\x03"))
	}()

	_, err := Run(t.Context(), cfg)

	// Require a clean leave once the reading is over
	if err != nil || !read.Load() {
		t.Errorf("Run() = %v, home read %v, want a clean leave after the reading", err, read.Load())
	}
}

// The app ends a reading of the home that waits on its context once the user leaves, so leaving stays quick.
func TestAppEndsAReadingOfTheHomeOnLeaving(t *testing.T) {
	in, typed := io.Pipe()
	reading := make(chan struct{})
	cfg := Config{
		Home: func(ctx context.Context) menu.Home {
			close(reading)
			<-ctx.Done()
			return menu.Home{}
		},
		Options: []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(io.Discard), tea.WithWindowSize(usualWidth, usualHeight)},
	}
	go func() {
		<-reading
		_, _ = typed.Write([]byte("\x03"))
	}()
	ran := make(chan error, 1)

	go func() {
		_, err := Run(t.Context(), cfg)
		ran <- err
	}()

	// Require a clean leave soon after ctrl+c
	select {
	case err := <-ran:
		// Require the leave clean
		if err != nil {
			t.Errorf("Run() = %v, want a clean leave", err)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("Run() still waits on the reading of the home, want it ended on leaving")
	}
}

// recorded plays back the output and the end recorded for each command, by its arguments, as a page that shows
// recorded runs of the menu does.
type recorded map[string]string

// Capture writes the output recorded for the command.
func (r recorded) Capture(args []string, _ string, out io.Writer) error {
	_, err := io.WriteString(out, r[strings.Join(args, " ")])
	return err
}

// Terminal ends the command at once with the output recorded for it as its reason.
func (r recorded) Terminal(args []string, done func(err error, reason string) tea.Msg) tea.Cmd {
	return func() tea.Msg { return done(nil, r[strings.Join(args, " ")]) }
}

// A runner that plays back recorded results stands in for the binary, the app showing what it recorded.
func TestAppShowsTheResultsARunnerPlaysBack(t *testing.T) {
	m := appOn(t, Config{
		Home:       func(context.Context) menu.Home { return menu.Home{Dir: fixture.HomeDir, Exists: true} },
		Background: DarkBackground,
		Runner:     recorded{allowLine: fixture.Message + "\n"},
	})
	m.width, m.height = usualWidth, usualHeight
	m, _ = settle(m, m.Init())

	m, _ = drive(allowing(t, m), enter)

	view := stripped(m.View().Content)
	// Require the recorded output and the success it ended in
	if m.failed || !strings.Contains(view, fixture.Message) || !strings.Contains(view, "✓ done") {
		t.Errorf("failed %v, view:\n%s", m.failed, view)
	}
}
