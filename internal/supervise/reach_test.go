package supervise_test

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// The user's systemd manager counts as in reach once it answers the question for its environment, which reads it alone.
func TestReachAsksTheUserManagerForItsEnvironmentAlone(t *testing.T) {
	m, c := aSystemd(t)

	err := m.Reach(t.Context())

	want := [][]string{{"systemctl", "--user", "show-environment"}}
	// Require the manager in reach after the one question that reads it
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Reach = %v, ran (-want +got):\n%s", err, diff)
	}
}

// A systemd manager that stays silent is out of reach, with the one step that brings it up on this machine.
func TestReachNamesTheStepThatBringsUpTheUserManager(t *testing.T) {
	m, c := aSystemd(t)
	c.refused = map[string]bool{environment: true}

	err := m.Reach(t.Context())

	var out *supervise.Unreachable
	want := "run o3s in a login session of your own, a desktop or SSH login, which starts your user manager"
	// Require the manager out of reach, with the login session that brings it up and the reason it gave
	if !errors.As(err, &out) || out.Step != want || !errors.Is(err, supervise.ErrUnavailable) || !errors.Is(err, errRefused) {
		t.Errorf("Reach = %v, want out of reach with the step %q", err, want)
	}
}

// Install reports a silent systemd manager in the very words Reach does, so the two always agree.
func TestInstallReportsTheUserManagerAsReachDoes(t *testing.T) {
	m, c := aSystemd(t)
	c.refused = map[string]bool{environment: true}

	installed, reached := m.Install(t.Context()), m.Reach(t.Context())

	// Require the same report from both
	if installed == nil || reached == nil || installed.Error() != reached.Error() {
		t.Errorf("Install = %v, Reach = %v, want the same report", installed, reached)
	}
}

// The user's launchd domain counts as in reach once launchctl prints it.
func TestReachAsksForTheUsersLaunchdDomain(t *testing.T) {
	m, c := aLaunchd(t)

	err := m.Reach(t.Context())

	want := [][]string{{"launchctl", "print", domain}}
	// Require the domain in reach after the one question that reads it
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Reach = %v, ran (-want +got):\n%s", err, diff)
	}
}

// A launchd domain that stays out of reach names the desktop login that brings it up.
func TestReachNamesTheDesktopLoginThatBringsUpTheDomain(t *testing.T) {
	m, c := aLaunchd(t)
	c.refused = map[string]bool{"launchctl print " + domain: true}

	err := m.Reach(t.Context())

	var out *supervise.Unreachable
	want := "log in to this Mac's desktop as this user, which starts the user's launchd domain"
	// Require the domain out of reach, with the desktop login and the reason it gave
	if !errors.As(err, &out) || out.Step != want || !errors.Is(err, supervise.ErrUnavailable) || !errors.Is(err, errRefused) {
		t.Errorf("Reach = %v, want out of reach with the step %q", err, want)
	}
}

// Task Scheduler is in reach for a user who holds a desktop session, the one it runs the task in, so Reach asks it
// nothing and asks for the user's session alone.
func TestReachFindsTaskSchedulerWithTheUsersDesktop(t *testing.T) {
	m, c := aTaskScheduler(t)
	var asked []string
	m.Desktop = func(user string) (bool, error) { asked = append(asked, user); return true, nil }

	err := m.Reach(t.Context())

	// Require Task Scheduler in reach, with no command run and the user's own session asked for
	if diff := cmp.Diff([]string{fixture.UserSID}, asked); err != nil || len(c.ran) != 0 || diff != "" {
		t.Errorf("Reach = %v after %v, asked (-want +got):\n%s", err, c.ran, diff)
	}
}

// A user without a desktop session is out of Task Scheduler's reach, as it runs the task in an existing interactive
// session alone, so Reach names the desktop sign-in.
func TestReachNamesTheDesktopSignInWhereTheUserHoldsNoSession(t *testing.T) {
	m, _ := aTaskScheduler(t)
	m.Desktop = func(string) (bool, error) { return false, nil }

	err := m.Reach(t.Context())

	var out *supervise.Unreachable
	want := "sign in to this PC's desktop as this user, the session Task Scheduler runs the host process in"
	// Require Task Scheduler out of reach, with the desktop sign-in
	if !errors.As(err, &out) || out.Step != want || !errors.Is(err, supervise.ErrUnavailable) {
		t.Errorf("Reach = %v, want out of reach with the step %q", err, want)
	}
}

// Sessions that stay unread leave Task Scheduler in reach, as nothing shows the user without one, and the start names
// what it meets.
func TestReachLeavesTaskSchedulerInReachWhereTheSessionsStayUnread(t *testing.T) {
	m, _ := aTaskScheduler(t)
	m.Desktop = func(string) (bool, error) { return false, errRefused }

	err := m.Reach(t.Context())

	// Require Task Scheduler in reach
	if err != nil {
		t.Errorf("Reach = %v, want nil", err)
	}
}
