package supervise_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// The user ID and the names the test's home runs by in the user's launchd domain.
const (
	userID = 501
	label  = "io.github.agentic-software-engineers.o3s.host.dev"
	domain = "gui/501"
	target = domain + "/" + label
)

// aLaunchd is the launchd manager of the test's home, its agents in a folder of the test's own, run by the stand-in
// manager.
func aLaunchd(t *testing.T) (supervise.Launchd, *commands) {
	t.Helper()
	c := &commands{}
	return supervise.Launchd{Service: aService(t), Run: c.run, Agents: t.TempDir(), UID: userID, Settle: time.Second}, c
}

// The agent runs the home's host process at login and again after a failure, apart from a clean stop.
func TestTheAgentRunsTheHomesHostProcess(t *testing.T) {
	s := aService(t)

	plist := supervise.Plist(s)

	golden.RequireEqual(t, plist)
}

// The agent keeps a binary path and variables with the characters XML reserves as they are.
func TestTheAgentEscapesWhatXMLReserves(t *testing.T) {
	s := aService(t)
	s.Binary = `/home/ubuntu/<o3s> & "tools"/o3s`
	s.Env = []string{"XDG_STATE_HOME=/home/ubuntu/state & more"}

	plist := supervise.Plist(s)

	golden.RequireEqual(t, plist)
}

// A new agent is kept among the user's agents and loaded into the user's domain, which starts it, once the domain
// answers and the earlier agent has left it.
func TestInstallBootstrapsANewAgent(t *testing.T) {
	m, c := aLaunchd(t)
	c.refused = map[string]bool{"launchctl print " + target: true}
	path := filepath.Join(m.Agents, label+".plist")

	err := m.Install(t.Context())

	// Stop when the install fails
	if err != nil {
		t.Fatalf("Install = %v", err)
	}
	want := [][]string{
		{"launchctl", "print", domain},
		{"launchctl", "bootout", target},
		{"launchctl", "print", target},
		{"launchctl", "enable", target},
		{"launchctl", "bootstrap", domain, path},
	}
	// Report commands other than the domain's answer, the replacement of the earlier agent and its load
	if diff := cmp.Diff(want, c.ran); diff != "" {
		t.Errorf("Install ran (-want +got):\n%s", diff)
	}
	// Report an agent file other than the one the service renders
	if got := held(t, path); got != string(supervise.Plist(m.Service)) {
		t.Errorf("agent file = %q, want %q", got, supervise.Plist(m.Service))
	}
}

// A loaded agent that matches the service is left running as it is.
func TestInstallLeavesACurrentAgentAlone(t *testing.T) {
	m, c := aLaunchd(t)
	c.refused = map[string]bool{"launchctl print " + target: true}
	// Stop when the earlier install fails
	if err := m.Install(t.Context()); err != nil {
		t.Fatalf("Setup: Install = %v", err)
	}
	c.ran = nil
	c.refused = nil

	err := m.Install(t.Context())

	want := [][]string{{"launchctl", "print", target}}
	// Require the domain asked once and nothing replaced
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Install = %v, ran (-want +got):\n%s", err, diff)
	}
}

// A user domain that stays out of reach is reported with the one step that brings it up, and the agent stays
// unwritten.
func TestInstallNamesTheStepThatBringsUpTheDomain(t *testing.T) {
	m, c := aLaunchd(t)
	c.refused = map[string]bool{"launchctl print " + domain: true}

	err := m.Install(t.Context())

	want := "the host process runs under the user's service manager, which is out of reach: log in to this Mac's desktop as this user, which starts the user's launchd domain: refused"
	// Require the domain named out of reach along with the step and its reason
	if !errors.Is(err, supervise.ErrUnavailable) || !errors.Is(err, errRefused) || err.Error() != want {
		t.Errorf("Install = %v, want %q", err, want)
	}
	// Report an agent written for a domain out of reach
	if _, err := os.Stat(filepath.Join(m.Agents, label+".plist")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("agent file after a silent domain: %v, want it unwritten", err)
	}
}

// An earlier agent that stays in the domain past the wait is reported, and the new one stays unloaded.
func TestInstallReportsAnAgentThatStaysLoaded(t *testing.T) {
	m, c := aLaunchd(t)
	m.Settle = 200 * time.Millisecond

	err := m.Install(t.Context())

	// Require the agent named still loaded
	if !errors.Is(err, supervise.ErrStaysLoaded) {
		t.Errorf("Install = %v, want ErrStaysLoaded", err)
	}
	// Report a load of the new agent over the earlier one
	for _, cmd := range c.ran {
		// Look for the load among the commands
		if cmd[1] == "bootstrap" {
			t.Errorf("Install ran %v while the earlier agent stayed", cmd)
		}
	}
}

// The service counts as installed while its agent file exists and the domain holds it.
func TestInstalledAsksTheDomain(t *testing.T) {
	tests := map[string]struct {
		installed bool
		refused   bool
		want      bool
	}{
		"loaded":        {installed: true, want: true},
		"left unloaded": {installed: true, refused: true},
		"absent":        {},
	}
	// Ask the domain in every state
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m, c := aLaunchd(t)
			c.refused = map[string]bool{"launchctl print " + target: true}
			// Install the agent where the state has one
			if tt.installed {
				// Stop when the install fails
				if err := m.Install(t.Context()); err != nil {
					t.Fatalf("Setup: Install = %v", err)
				}
			}
			c.refused = map[string]bool{"launchctl print " + target: tt.refused}

			got := m.Installed(t.Context())

			// Report an answer other than the domain's
			if got != tt.want {
				t.Errorf("Installed = %t, want %t", got, tt.want)
			}
		})
	}
}

// Start asks the domain to run the agent.
func TestStartKickstartsTheAgent(t *testing.T) {
	m, c := aLaunchd(t)

	err := m.Start(t.Context())

	want := [][]string{{"launchctl", "kickstart", target}}
	// Require the agent started through the domain
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Start = %v, ran (-want +got):\n%s", err, diff)
	}
}

// Uninstall unloads the agent from the domain, which stops it, and deletes its file.
func TestUninstallBootsOutAndRemovesTheAgent(t *testing.T) {
	m, c := aLaunchd(t)
	c.refused = map[string]bool{"launchctl print " + target: true}
	// Stop when the earlier install fails
	if err := m.Install(t.Context()); err != nil {
		t.Fatalf("Setup: Install = %v", err)
	}
	c.ran = nil
	c.refused = nil

	err := m.Uninstall(t.Context())

	want := [][]string{
		{"launchctl", "print", target},
		{"launchctl", "bootout", target},
	}
	// Require the agent unloaded through the domain
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Uninstall = %v, ran (-want +got):\n%s", err, diff)
	}
	// Report an agent file left behind
	if _, err := os.Stat(filepath.Join(m.Agents, label+".plist")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("agent file after Uninstall: %v, want it gone", err)
	}
}
