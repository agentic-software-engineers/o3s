package supervise_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// The question that asks logind whether it keeps the test's user's manager running from boot, and the command that has
// it do so.
const (
	lingerShown  = "loginctl show-user " + fixture.HostUser + " --property=Linger --value"
	lingerEnable = "loginctl --no-ask-password enable-linger " + fixture.HostUser
)

// aLinger is the lingering of the test's user, run by the stand-in logind, which answers that it holds the lingering
// as the test gives it.
func aLinger(lingers string) (supervise.Linger, *commands) {
	c := &commands{printed: map[string]string{lingerShown: lingers + "\n"}}
	return supervise.Linger{Run: c.run, User: fixture.HostUser}, c
}

// Enable has logind keep the user's manager running from boot, where it stops at logout, and leaves nothing to the
// user.
func TestEnableTurnsLingeringOnForTheUser(t *testing.T) {
	l, c := aLinger("no")

	step := l.Enable(t.Context())

	want := [][]string{
		{"loginctl", "show-user", fixture.HostUser, "--property=Linger", "--value"},
		{"loginctl", "--no-ask-password", "enable-linger", fixture.HostUser},
	}
	// Report commands other than the question and the change
	if diff := cmp.Diff(want, c.ran); diff != "" {
		t.Errorf("Enable ran (-want +got):\n%s", diff)
	}
	// Report a step left to the user
	if step != "" {
		t.Errorf("Enable = %q, want no step", step)
	}
}

// Enable leaves the lingering logind holds already as it is.
func TestEnableLeavesLingeringThatIsOn(t *testing.T) {
	l, c := aLinger("yes")

	step := l.Enable(t.Context())

	want := [][]string{{"loginctl", "show-user", fixture.HostUser, "--property=Linger", "--value"}}
	// Report commands beyond the question
	if diff := cmp.Diff(want, c.ran); diff != "" {
		t.Errorf("Enable ran (-want +got):\n%s", diff)
	}
	// Report a step left to the user
	if step != "" {
		t.Errorf("Enable = %q, want no step", step)
	}
}

// Enable names the administrator's step where logind leaves the lingering to one.
func TestEnableNamesTheStepWhereLogindRefuses(t *testing.T) {
	l, c := aLinger("no")
	c.refused = map[string]bool{lingerEnable: true}

	step := l.Enable(t.Context())

	// Require the step that turns the lingering on as root
	if want := "sudo loginctl enable-linger " + fixture.HostUser; step != want {
		t.Errorf("Enable = %q, want %q", step, want)
	}
}

// Enabled reports the lingering as logind holds it.
func TestEnabledReadsTheLingeringLogindHolds(t *testing.T) {
	on, _ := aLinger("yes")
	off, _ := aLinger("no")

	gotOn, gotOff := on.Enabled(t.Context()), off.Enabled(t.Context())

	// Require the lingering as logind answers
	if !gotOn || gotOff {
		t.Errorf("Enabled = %v and %v, want true for yes and false for no", gotOn, gotOff)
	}
}

// Step names the administrator's step that keeps the user's manager running from boot.
func TestStepNamesTheAdministratorsLingering(t *testing.T) {
	l, _ := aLinger("no")

	step := l.Step()

	// Require the step that turns the lingering on as root
	if want := "sudo loginctl enable-linger " + fixture.HostUser; step != want {
		t.Errorf("Step() = %q, want %q", step, want)
	}
}

// Grant takes the administrator's step, which asks for the administrator's password on the terminal.
func TestGrantTakesTheAdministratorsStep(t *testing.T) {
	l, c := aLinger("no")

	err := l.Grant(t.Context())

	want := [][]string{{"sudo", "loginctl", "enable-linger", fixture.HostUser}}
	// Report commands other than the administrator's step
	if err != nil || !cmp.Equal(want, c.ran) {
		t.Errorf("Grant() = %v, ran %v, want %v", err, c.ran, want)
	}
}
