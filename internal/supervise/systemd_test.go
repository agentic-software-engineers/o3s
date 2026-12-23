package supervise_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// The unit the test's home runs as, the question that asks the manager whether it holds the unit enabled, and the one
// that asks whether the manager answers at all.
const (
	unitName    = "o3s-host-dev.service"
	unitFile    = "systemctl --user show --property=UnitFileState --value " + unitName
	environment = "systemctl --user show-environment"
)

// aSystemd is the systemd manager of the test's home on a machine booted with systemd, its units in a folder of the
// test's own, run by the stand-in manager, which holds every unit enabled.
func aSystemd(t *testing.T) (supervise.Systemd, *commands) {
	t.Helper()
	c := &commands{printed: map[string]string{unitFile: "enabled\n"}}
	return supervise.Systemd{Service: aService(t), Run: c.run, Units: t.TempDir(), Booted: true}, c
}

// The unit runs the home's host process, restarts it after a failure, and starts with the user's login.
func TestTheUnitRunsTheHomesHostProcess(t *testing.T) {
	s := aService(t)

	unit := supervise.Unit(s)

	golden.RequireEqual(t, unit)
}

// The unit keeps a binary path and variables with spaces, quotes and percent signs as they are.
func TestTheUnitQuotesWhatSystemdWouldRead(t *testing.T) {
	s := aService(t)
	s.Binary = `/home/ubuntu/My "o3s" 100%/o3s`
	s.Env = []string{`XDG_STATE_HOME=/home/ubuntu/state 50%\x`}

	unit := supervise.Unit(s)

	golden.RequireEqual(t, unit)
}

// A new unit is kept among the user's units and enabled by its name for every login, once the manager answers.
func TestInstallWritesAndEnablesANewUnit(t *testing.T) {
	m, c := aSystemd(t)
	path := filepath.Join(m.Units, unitName)

	err := m.Install(t.Context())

	// Stop when the install fails
	if err != nil {
		t.Fatalf("Install = %v", err)
	}
	want := [][]string{
		{"systemctl", "--user", "show-environment"},
		{"systemctl", "--user", "disable", "--now", unitName},
		{"systemctl", "--user", "enable", unitName},
	}
	// Report commands other than the manager's answer, the replacement of the earlier unit and its enabling
	if diff := cmp.Diff(want, c.ran); diff != "" {
		t.Errorf("Install ran (-want +got):\n%s", diff)
	}
	// Report a unit file other than the one the service renders
	if got := held(t, path); got != string(supervise.Unit(m.Service)) {
		t.Errorf("unit file = %q, want %q", got, supervise.Unit(m.Service))
	}
}

// An enabled unit that matches the service is left running as it is.
func TestInstallLeavesACurrentUnitAlone(t *testing.T) {
	m, c := aSystemd(t)
	// Stop when the earlier install fails
	if err := m.Install(t.Context()); err != nil {
		t.Fatalf("Setup: Install = %v", err)
	}
	c.ran = nil

	err := m.Install(t.Context())

	want := [][]string{strings.Fields(unitFile)}
	// Require the manager asked once and nothing replaced
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Install = %v, ran (-want +got):\n%s", err, diff)
	}
}

// A unit whose binary changed takes the place of the earlier one, whose process stops with it.
func TestInstallReplacesAChangedUnit(t *testing.T) {
	m, c := aSystemd(t)
	// Stop when the earlier install fails
	if err := m.Install(t.Context()); err != nil {
		t.Fatalf("Setup: Install = %v", err)
	}
	c.ran = nil
	m.Service.Binary += "-rc"

	err := m.Install(t.Context())

	want := [][]string{
		{"systemctl", "--user", "show-environment"},
		{"systemctl", "--user", "disable", "--now", unitName},
		{"systemctl", "--user", "enable", unitName},
	}
	// Require the earlier unit stopped and the changed one enabled
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Install = %v, ran (-want +got):\n%s", err, diff)
	}
}

// A manager that stays silent is reported out of reach with the one step that brings it up on this machine, and the
// unit stays unwritten.
func TestInstallNamesTheStepThatBringsUpTheManager(t *testing.T) {
	tests := map[string]struct {
		booted bool
		wsl    bool
		want   string
	}{
		"WSL without systemd": {
			wsl:  true,
			want: "the host process runs under the user's service manager, which is out of reach: run WSL 2 from the Microsoft Store, add the lines [boot] and systemd=true to /etc/wsl.conf, run wsl.exe --shutdown from Windows, and open the distribution again: refused",
		},
		"Linux without systemd": {
			want: "the host process runs under the user's service manager, which is out of reach: boot this machine with systemd, whose user manager runs the host process: refused",
		},
		"systemd outside a login session": {
			booted: true,
			want:   "the host process runs under the user's service manager, which is out of reach: run o3s in a login session of your own, a desktop or SSH login, which starts your user manager: refused",
		},
	}
	// Ask the manager on every kind of machine
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m, c := aSystemd(t)
			m.Booted, m.WSL = tt.booted, tt.wsl
			c.refused = map[string]bool{environment: true}

			err := m.Install(t.Context())

			// Require the manager named out of reach along with the step and its reason
			if !errors.Is(err, supervise.ErrUnavailable) || !errors.Is(err, errRefused) || err.Error() != tt.want {
				t.Errorf("Install = %v, want %q", err, tt.want)
			}
			// Report a unit written for a manager out of reach
			if _, err := os.Stat(filepath.Join(m.Units, unitName)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("unit file after a silent manager: %v, want it unwritten", err)
			}
		})
	}
}

// The service counts as installed while the manager answers that it holds the unit enabled.
func TestInstalledAsksTheManager(t *testing.T) {
	tests := map[string]struct {
		state   string
		refused bool
		want    bool
	}{
		"enabled":      {state: "enabled\n", want: true},
		"disabled":     {state: "disabled\n"},
		"out of reach": {refused: true},
	}
	// Ask the manager in every state
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m, c := aSystemd(t)
			c.printed = map[string]string{unitFile: tt.state}
			c.refused = map[string]bool{unitFile: tt.refused}

			got := m.Installed(t.Context())

			// Report an answer other than the manager's
			if got != tt.want {
				t.Errorf("Installed = %t, want %t", got, tt.want)
			}
		})
	}
}

// Start asks the manager to run the unit.
func TestStartStartsTheUnit(t *testing.T) {
	m, c := aSystemd(t)

	err := m.Start(t.Context())

	want := [][]string{{"systemctl", "--user", "start", unitName}}
	// Require the unit started through the manager
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Start = %v, ran (-want +got):\n%s", err, diff)
	}
}

// Uninstall stops and disables the unit whatever state the manager holds it in, and deletes its file.
func TestUninstallDisablesAndRemovesTheUnit(t *testing.T) {
	m, c := aSystemd(t)
	// Stop when the earlier install fails
	if err := m.Install(t.Context()); err != nil {
		t.Fatalf("Setup: Install = %v", err)
	}
	c.ran = nil
	c.printed = map[string]string{unitFile: "disabled\n"}

	err := m.Uninstall(t.Context())

	want := [][]string{{"systemctl", "--user", "disable", "--now", unitName}}
	// Require the unit stopped and disabled through the manager
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Uninstall = %v, ran (-want +got):\n%s", err, diff)
	}
	// Report a unit file left behind
	if _, err := os.Stat(filepath.Join(m.Units, unitName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("unit file after Uninstall: %v, want it gone", err)
	}
}

// Uninstall of a unit whose file is gone finds it removed, and leaves the manager alone.
func TestUninstallFindsAMissingUnitRemoved(t *testing.T) {
	m, c := aSystemd(t)

	err := m.Uninstall(t.Context())

	// Require the removal done, with the manager left alone
	if err != nil || len(c.ran) != 0 {
		t.Errorf("Uninstall = %v after %v, want nil and no command", err, c.ran)
	}
}
