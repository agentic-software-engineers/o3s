package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/cvt"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/report"
)

// screenOf is a terminal emulator that takes everything a pseudo-terminal's program draws, read back whole.
type screenOf struct {
	mu sync.Mutex
	e  *cvt.Emulator
}

// Write hands the drawn bytes to the emulator.
func (s *screenOf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.e.Write(p)
}

// text is the screen the emulator shows, each line without its padding.
func (s *screenOf) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	lines := strings.Split(s.e.String(), "\n")
	// Trim the padding of every line
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// cooked turns a terminal's output mode back to cooked, so it takes a line feed as a carriage return too, as a process
// that restores the mode it found does.
func cooked(t *testing.T, tty *os.File) {
	t.Helper()
	tio, err := unix.IoctlGetTermios(int(tty.Fd()), unix.TCGETS)
	// Stop on a mode that fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	tio.Oflag |= unix.OPOST | unix.ONLCR
	// Stop on a mode that fails to change
	if err := unix.IoctlSetTermios(int(tty.Fd()), unix.TCSETS, tio); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}

// runSteps runs the menu with the options given on a command that reports three steps, letting the spinner turn on
// each before it settles. It calls turn once the first step runs, and hands back the screen read once every step
// settled, before the menu leaves.
func runSteps(t *testing.T, turn func(), read func() string, options ...tea.ProgramOption) string {
	t.Helper()
	steps := []report.Planned{filesStep, vmStep, hostStep}
	ended := make(chan struct{})
	run := func(_ []string, _ io.Reader, out, _ io.Writer) (string, error) {
		enc := json.NewEncoder(out)
		_ = enc.Encode(report.Event{Kind: report.PlanEvent, Steps: steps})
		// Start every step, let the spinner turn on it, and settle it
		for i, s := range steps {
			_ = enc.Encode(started(s))
			_ = enc.Encode(report.Event{Kind: report.NoteEvent, Key: s.Key, Text: fixture.Message})
			// Turn the screen once the first step runs
			if i == 0 {
				turn()
			}
			time.Sleep(400 * time.Millisecond)
			_ = enc.Encode(settled(s))
		}
		close(ended)
		return "", nil
	}
	cfg := Config{
		Home:    func(context.Context) menu.Home { return menu.Home{Dir: fixture.HomeDir, Exists: true} },
		Runner:  InProcess{Run: run},
		Options: append(options, tea.WithEnvironment([]string{"TERM=xterm-256color"})),
	}
	p := tea.NewProgram(newModel(cfg, func() menu.Home { return cfg.Home(t.Context()) }), cfg.Options...)
	var screen string
	go func() {
		time.Sleep(500 * time.Millisecond)
		making := making
		p.Send(plannedMsg{{Args: []string{"init"}, Progress: &making}})
		<-ended
		time.Sleep(time.Second)
		screen = read()
		p.Quit()
	}()
	// Stop on a program that fails to run
	if _, err := p.Run(); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	return screen
}

// requireWhole requires every step's line on the screen whole, its title from the left edge on.
func requireWhole(t *testing.T, screen string) {
	t.Helper()
	// Look for every step's line
	for _, s := range []report.Planned{filesStep, vmStep, hostStep} {
		// Report a title drawn over
		if !strings.Contains(screen, fmt.Sprintf("  %-22s   ✓ done", s.Title)) {
			t.Errorf("screen lacks %s whole:\n%s", s.Title, screen)
		}
	}
}

// Steps that settle while the spinner turns keep their lines whole on a real terminal, even once something turns the
// terminal's output mode back to cooked part way through the run.
func TestSettledStepsStayWholeOnATerminalTurnedCooked(t *testing.T) {
	ptmx, tty, err := pty.Open()
	// Stop on a pseudo-terminal that fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = ptmx.Close(); _ = tty.Close() })
	_ = pty.Setsize(ptmx, &pty.Winsize{Cols: fixture.TerminalColumns, Rows: fixture.TerminalRows})
	shown := &screenOf{e: cvt.NewEmulator(fixture.TerminalColumns, fixture.TerminalRows)}
	go func() { _, _ = io.Copy(io.Discard, shown.e) }()
	go func() { _, _ = io.Copy(shown, ptmx) }()

	screen := runSteps(t, func() { cooked(t, tty) }, shown.text, onTerminal(tty, tty)...)

	requireWhole(t, screen)
	golden.RequireEqual(t, screen)
}

// A page draws the steps the same whether its terminal takes a line feed as a carriage return too or as a move down
// alone, every line whole.
func TestAPageDrawsTheSameWithAndWithoutNewlineMapping(t *testing.T) {
	var drawn syncBytes
	keys, typed := io.Pipe()
	t.Cleanup(func() { _ = typed.Close() })

	var mapped string
	read := func() string {
		mapped = cardOf(drawn.bytes(), true)
		return cardOf(drawn.bytes(), false)
	}

	plain := runSteps(t, func() {}, read, tea.WithInput(keys), tea.WithOutput(Page(&drawn)), tea.WithWindowSize(fixture.TerminalColumns, fixture.TerminalRows))

	requireWhole(t, plain)
	// Require the same screen whether the terminal maps a line feed or not
	if plain != mapped {
		t.Errorf("screen without mapping:\n%s\nwith mapping:\n%s", plain, mapped)
	}
}

// syncBytes is a buffer the program writes to and the test reads from in turn.
type syncBytes struct {
	mu  sync.Mutex
	buf []byte
}

// Write appends the bytes.
func (b *syncBytes) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	return len(p), nil
}

// bytes is everything written so far.
func (b *syncBytes) bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf...)
}

// cardOf is the screen a terminal shows once it took the bytes given, taking a line feed as a carriage return too
// where it maps line feeds, each line without its padding.
func cardOf(drawn []byte, mapped bool) string {
	// Take every line feed as a carriage return too where the terminal maps them
	if mapped {
		drawn = bytes.ReplaceAll(drawn, []byte("\n"), []byte("\r\n"))
	}
	shown := &screenOf{e: cvt.NewEmulator(fixture.TerminalColumns, fixture.TerminalRows)}
	go func() { _, _ = io.Copy(io.Discard, shown.e) }()
	_, _ = shown.Write(drawn)
	return shown.text()
}
