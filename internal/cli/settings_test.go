package cli_test

import (
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A page reads the settings of the home the menu works on.
func TestAPageReadsTheSettings(t *testing.T) {
	aHome(t)
	want, _ := os.ReadFile(config.File)

	got, ok, err := cli.Settings()

	// Require the file as the home holds it
	if err != nil || !ok || string(got) != string(want) {
		t.Errorf("Settings() = %q, %v, %v, want %q", got, ok, err, want)
	}
}

// A page on a machine without a home learns there are no settings yet.
func TestAPageLearnsThereAreNoSettingsYet(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Chdir(t.TempDir())

	got, ok, err := cli.Settings()

	// Require no settings and no failure
	if err != nil || ok || got != nil {
		t.Errorf("Settings() = %q, %v, %v, want nothing", got, ok, err)
	}
}

// Settings a page saves land in the home in the shape o3s writes, which the page reads back.
func TestAPageSavesSettingsInTheShapeO3sWrites(t *testing.T) {
	aHome(t)
	typed := `{"hosts": [{"name": "` + fixture.Host + `", "ports": [443], "neededBy": {"run": ["user"]}}]}`

	saved, err := cli.SaveSettings([]byte(typed))
	held, _ := os.ReadFile(config.File)

	// Require the file as written, holding the host, in the shape o3s writes
	if err != nil || string(saved) != string(held) || !strings.Contains(string(held), "\n  \"hosts\"") || !strings.Contains(string(held), fixture.Host) {
		t.Errorf("SaveSettings() = %q, %v, home holds %q, want the host in the shape o3s writes", saved, err, held)
	}
}

// Settings that break a rule of the file stay out of the home, and the page learns which rule.
func TestAPageLearnsWhichRuleSettingsBreak(t *testing.T) {
	aHome(t)
	before, _ := os.ReadFile(config.File)
	broken := []byte(`{"unknown": true}`)

	checked := cli.CheckSettings(broken)
	_, saved := cli.SaveSettings(broken)
	after, _ := os.ReadFile(config.File)

	// Require both to name the field, and the home as it was
	if checked == nil || saved == nil || !strings.Contains(checked.Error(), "unknown") || string(after) != string(before) {
		t.Errorf("CheckSettings() = %v, SaveSettings() = %v, home %q, want the unknown field named and the home as it was", checked, saved, after)
	}
}

// The page hears of every command the menu ran, so it reads the settings anew.
func TestThePageHearsOfACommandTheMenuRan(t *testing.T) {
	aHome(t)
	var out strings.Builder
	// Stop when the host stays out of the home
	if err := cli.InProcess(t.Context()).Capture([]string{"firewall", "add", fixture.Host}, "", &out); err != nil {
		t.Fatalf("Setup: %v, output:\n%s", err, out.String())
	}
	in, typed := io.Pipe()
	shown := &shows{text: "Remove " + fixture.Host + "?", shown: make(chan struct{})}
	ran := make(chan struct{}, 1)
	var told atomic.Int32
	options := []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(shown), tea.WithWindowSize(fixture.TerminalColumns, fixture.TerminalRows)}
	go func() {
		// Take the removal once its review shows, and leave once the command ran
		select {
		case <-shown.shown:
			_, _ = typed.Write([]byte("r"))
			select {
			case <-ran:
			case <-time.After(5 * time.Second):
			}
		case <-time.After(5 * time.Second):
		}
		_, _ = typed.Write([]byte("\x03"))
	}()

	err := cli.Menu(t.Context(), cli.Page{At: "firewall/Allowed/<host>/remove/done", Ran: func() {
		told.Add(1)
		// Wake the typing once, however many commands ran
		select {
		case ran <- struct{}{}:
		default:
		}
	}, Options: options})
	data, _ := os.ReadFile(config.File)

	// Require the host removed and the page told
	if err != nil || strings.Contains(string(data), fixture.Host) || told.Load() == 0 {
		t.Errorf("Menu() = %v, home %q, want the host removed and the page told", err, data)
	}
}
