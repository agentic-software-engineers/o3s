package supervise

import (
	"context"
	"errors"
	"fmt"
)

// Unreachable is a user's service manager out of reach, with the one step that brings it up and the reason the
// manager gave.
type Unreachable struct {
	// Step is the one step that brings up the user's manager on this machine.
	Step string
	// Err is the reason the manager gave.
	Err error
}

// Error names the manager out of reach, the step that brings it up and the reason the manager gave.
func (u *Unreachable) Error() string {
	return fmt.Sprintf("%s: %s: %s", ErrUnavailable, u.Step, u.Err)
}

// Unwrap hands back ErrUnavailable and the reason the manager gave.
func (u *Unreachable) Unwrap() []error {
	return []error{ErrUnavailable, u.Err}
}

// Reach asks the user's service manager on this system whether it answers, and hands back an *Unreachable with the
// step that brings it up where it stays silent. It reads the manager alone, the same way Install does before it
// registers a service.
func Reach(ctx context.Context) error {
	m, err := New(Service{})
	// Hand back a system outside the ones o3s supervises the host process on
	if err != nil {
		return err
	}
	return m.Reach(ctx)
}

// Reach asks the user's systemd manager for its environment, a question that reads the manager alone and succeeds
// once the manager answers on its bus.
func (m Systemd) Reach(ctx context.Context) error {
	// Name the step that brings up a manager that stays silent
	if _, err := m.systemctl(ctx, "show-environment"); err != nil {
		return &Unreachable{Step: m.step(), Err: err}
	}
	return nil
}

// Reach asks for the user's launchd domain, which the desktop login brings up.
func (m Launchd) Reach(ctx context.Context) error {
	// Name the desktop login where the domain stays out of reach
	if _, err := m.Run(ctx, "launchctl", "print", m.domain()); err != nil {
		return &Unreachable{Step: desktopStep, Err: err}
	}
	return nil
}

// signInStep enters the desktop sign-in, which opens the session Task Scheduler runs the task in.
const signInStep = "sign in to this PC's desktop as this user, the session Task Scheduler runs the host process in"

// errNoDesktop is a user without a desktop session, which a task of the interactive token logon type runs in alone.
var errNoDesktop = errors.New("the user holds no desktop session, and Task Scheduler runs the task in an existing interactive session alone")

// Reach finds Task Scheduler in reach where the user holds a desktop session, as the system runs it for every user and
// runs the task in the user's existing interactive session alone. Sessions that stay unread leave it in reach, as
// nothing shows the user without one, and the start names what it meets.
func (m TaskScheduler) Reach(context.Context) error {
	signedIn, err := m.Desktop(m.User)
	// Name the desktop sign-in where the user holds no session
	if err == nil && !signedIn {
		return &Unreachable{Step: signInStep, Err: errNoDesktop}
	}
	return nil
}
