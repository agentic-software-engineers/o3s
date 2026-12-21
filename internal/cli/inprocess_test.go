package cli_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
