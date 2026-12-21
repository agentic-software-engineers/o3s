package cli_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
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

// usualWidth and usualHeight are the size of a usual terminal.
const usualWidth, usualHeight = 80, 24

// The menu runs inside this process on the input, the output and the size the caller hands it, as a page that embeds
// it does.
func TestMenuRunsOnTheProgramTheCallerHandsIt(t *testing.T) {
	aHome(t)
	var out strings.Builder
	options := []tea.ProgramOption{tea.WithInput(strings.NewReader("\x03")), tea.WithOutput(&out), tea.WithWindowSize(usualWidth, usualHeight)}

	err := cli.Menu(t.Context(), options...)

	// Require a clean leave on ctrl+c from the input, the menu drawn to the output
	if err != nil || !strings.Contains(ansi.Strip(out.String()), "o3s") {
		t.Errorf("Menu() = %v, output:\n%q\nwant a clean leave and the menu drawn", err, out.String())
	}
}
