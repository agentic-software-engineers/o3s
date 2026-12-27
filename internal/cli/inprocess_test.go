package cli_test

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// A command the menu runs inside the process changes the home it runs in, as the binary's process does.
func TestInProcessRunsACommandOnTheHome(t *testing.T) {
	aHome(t)
	var out strings.Builder

	err := cli.InProcess(t.Context()).Capture([]string{"firewall", "add", fixture.Host}, "", &out)

	// Stop when the command fails
	if err != nil {
		t.Fatalf("Capture(firewall add %s) = %v, output:\n%s", fixture.Host, err, out.String())
	}
	data, err := os.ReadFile(filepath.Join(".", config.File))
	// Require the host in the file
	if err != nil || !strings.Contains(string(data), fmt.Sprintf("%q", fixture.Host)) {
		t.Errorf("home file = %q, %v, want %s in it", data, err, fixture.Host)
	}
}

// A command that fails inside the process hands back its failure and names it in its own words.
func TestInProcessNamesAFailureInItsOwnWords(t *testing.T) {
	aHome(t)
	var out strings.Builder

	reason, err := cli.InProcess(t.Context()).Run([]string{"firewall", "rm", fixture.AbsentName}, strings.NewReader(""), &out, &out)

	// Require the failure, its reason, and its words on the output
	if err == nil || reason != "error: "+err.Error() || !strings.Contains(out.String(), reason) {
		t.Errorf("Run(firewall rm %s) = %q, %v, output:\n%s", fixture.AbsentName, reason, err, out.String())
	}
}

// The menu runs inside this process on the input, the output and the size the caller hands it, as a page that embeds
// it does.
func TestMenuRunsOnTheProgramTheCallerHandsIt(t *testing.T) {
	aHome(t)
	var out strings.Builder
	options := []tea.ProgramOption{tea.WithInput(strings.NewReader("\x03")), tea.WithOutput(&out), tea.WithWindowSize(fixture.TerminalColumns, fixture.TerminalRows)}

	err := cli.Menu(t.Context(), cli.Page{Options: options})

	// Require a clean leave on ctrl+c from the input, the menu drawn to the output under its wordmark
	if err != nil || !markRow.MatchString(ansi.Strip(out.String())) {
		t.Errorf("Menu() = %v, output:\n%q\nwant a clean leave and the menu drawn", err, out.String())
	}
}

// The menu opens on a home whose host process never ran and leaves the state and runtime folders as they stand, as
// reading the home writes nothing.
func TestMenuOpensWithoutMakingTheHomesFolders(t *testing.T) {
	aHome(t)
	t.Setenv("XDG_RUNTIME_DIR", sockettest.Dir(t))
	before := folders(t, os.Getenv("XDG_STATE_HOME"), os.Getenv("XDG_RUNTIME_DIR"))
	in, typed := io.Pipe()
	out := &shows{text: "firewall", shown: make(chan struct{})}
	options := []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(out), tea.WithWindowSize(fixture.TerminalColumns, fixture.TerminalRows)}
	go func() {
		// Leave once the main menu shows, or once the menu had time enough to draw it
		select {
		case <-out.shown:
		case <-time.After(5 * time.Second):
		}
		_, _ = typed.Write([]byte("\x03"))
	}()

	err := cli.Menu(t.Context(), cli.Page{Options: options})

	after := folders(t, os.Getenv("XDG_STATE_HOME"), os.Getenv("XDG_RUNTIME_DIR"))
	// Require a clean leave from the main menu with every folder as it stood
	if diff := cmp.Diff(before, after); err != nil || !out.has() || diff != "" {
		t.Errorf("Menu() = %v, main menu shown %v, folders (-before +after):\n%s\nwant a clean leave and the folders as they stood", err, out.has(), diff)
	}
}

// folders lists every folder below the roots.
func folders(t *testing.T, roots ...string) []string {
	t.Helper()
	var all []string
	// Walk each root
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error { //nolint:gosec // the test walks the folders it made
			// Name each folder the walk reaches
			if err == nil && d.IsDir() {
				all = append(all, path)
			}
			return err
		})
		// Stop when a root fails to walk
		if err != nil {
			t.Fatalf("Setup: WalkDir(%s) = %v", root, err)
		}
	}
	return all
}

// The menu ends the reads of the stores' catalogs it started once the user leaves, so none runs on after it returns.
func TestMenuEndsItsCatalogReadsOnLeaving(t *testing.T) {
	aHome(t)
	asked, ended := make(chan struct{}), make(chan struct{})
	store := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(asked)
		<-r.Context().Done()
		close(ended)
	}))
	t.Cleanup(store.Close)
	t.Setenv(registry.SnapshotEnv, store.URL)
	c := config.Config{Stores: []config.Store{{ID: fixture.Store}}}
	// Stop when the home stays unwritten
	if err := c.Save("."); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}
	in, typed := io.Pipe()
	options := []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(io.Discard), tea.WithWindowSize(fixture.TerminalColumns, fixture.TerminalRows)}
	go func() {
		<-asked
		_, _ = typed.Write([]byte("\x03"))
	}()

	err := cli.Menu(t.Context(), cli.Page{Options: options})

	// Require the catalog's read ended soon after the menu returns
	select {
	case <-ended:
		// Require the leave clean
		if err != nil {
			t.Errorf("Menu() = %v, want a clean leave", err)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("Menu() = %v with the catalog's read still running, want it ended", err)
	}
}

// markRow matches a row of the wordmark, a run of braille cells.
var markRow = regexp.MustCompile(`[\x{2801}-\x{28ff}]{16}`)

// The menu opens at the screen the caller names by the map's name, with the main menu behind it.
func TestMenuOpensAtTheScreenTheCallerNames(t *testing.T) {
	aHome(t)
	in, typed := io.Pipe()
	out := &shows{text: "A name, a wildcard", shown: make(chan struct{})}
	options := []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(out), tea.WithWindowSize(fixture.TerminalColumns, fixture.TerminalRows)}
	go func() {
		// Leave once the question shows, or once the menu had time enough to draw it
		select {
		case <-out.shown:
		case <-time.After(5 * time.Second):
		}
		_, _ = typed.Write([]byte("\x03"))
	}()

	err := cli.Menu(t.Context(), cli.Page{At: "firewall/Allowed/+add/hosts", Options: options})

	// Require a clean leave from the question for the hosts
	if err != nil || !out.has() {
		t.Errorf("Menu(at the hosts to add) = %v, output:\n%q\nwant a clean leave from the question for the hosts", err, out.String())
	}
}

// The menu opens at a done screen's first question that takes typing, so the home stays as it is until the user types
// a value of their own.
func TestMenuOpensBeforeTheRunOfADoneScreen(t *testing.T) {
	aHome(t)
	before, _ := os.ReadFile(config.File)
	in, typed := io.Pipe()
	out := &shows{text: "A name, a wildcard", shown: make(chan struct{})}
	options := []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(out), tea.WithWindowSize(fixture.TerminalColumns, fixture.TerminalRows)}
	go func() {
		// Leave once the question shows, or once the menu had time enough to draw it
		select {
		case <-out.shown:
		case <-time.After(5 * time.Second):
		}
		_, _ = typed.Write([]byte("\x03"))
	}()

	err := cli.Menu(t.Context(), cli.Page{At: "firewall/Allowed/+add/done", Options: options})
	after, _ := os.ReadFile(config.File)

	// Require a clean leave from the hosts to type, the home as it was
	if err != nil || !out.has() || string(after) != string(before) {
		t.Errorf("Menu(at the added host) = %v, home %s, output:\n%q\nwant a clean leave from the hosts to type and the home as it was", err, after, out.String())
	}
}

// shows collects what the menu draws and closes shown once the text shows on it.
type shows struct {
	mu    sync.Mutex
	drawn strings.Builder
	text  string
	shown chan struct{}
	once  sync.Once
}

// Write collects the bytes the menu draws and closes shown once the text shows.
func (s *shows) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drawn.Write(p)
	// Close shown once the text shows
	if strings.Contains(ansi.Strip(s.drawn.String()), s.text) {
		s.once.Do(func() { close(s.shown) })
	}
	return len(p), nil
}

// has reports whether the text showed.
func (s *shows) has() bool {
	select {
	case <-s.shown:
		return true
	default:
		return false
	}
}

// String is everything the menu drew.
func (s *shows) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drawn.String()
}

// The menu turns away a name the map lacks, and names it.
func TestMenuNamesAScreenOutOfReach(t *testing.T) {
	aHome(t)
	var out strings.Builder
	options := []tea.ProgramOption{tea.WithInput(strings.NewReader("")), tea.WithOutput(&out), tea.WithWindowSize(fixture.TerminalColumns, fixture.TerminalRows)}

	err := cli.Menu(t.Context(), cli.Page{At: fixture.AbsentName, Options: options})

	// Require the failure that names the screen
	if !errors.Is(err, cli.ErrNoScreen) || !strings.Contains(err.Error(), fixture.AbsentName) {
		t.Errorf("Menu(at %s) = %v, want %v naming it", fixture.AbsentName, err, cli.ErrNoScreen)
	}
}
