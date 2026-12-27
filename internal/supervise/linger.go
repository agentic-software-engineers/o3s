package supervise

import (
	"context"
	"errors"
	"strings"
)

// ErrLoginOnly reports a system whose service manager starts the host process at the user's login alone.
var ErrLoginOnly = errors.New("o3s starts a home at boot on Linux, where systemd runs the user's manager from boot")

// Linger keeps the user's systemd manager running from the machine's boot, so the host process it starts runs before
// the user logs in. The manager stops at the user's last logout otherwise.
type Linger struct {
	// Run runs loginctl.
	Run Runner
	// User is the account whose manager runs from boot.
	User string
}

// Enabled reports whether logind keeps the user's manager running from boot.
func (l Linger) Enabled(ctx context.Context) bool {
	out, err := l.Run(ctx, "loginctl", "show-user", l.User, "--property=Linger", "--value")
	return err == nil && strings.TrimSpace(string(out)) == "yes"
}

// Enable has logind keep the user's manager running from boot, as the user's own right allows, and hands back the
// administrator's step that does it where logind leaves it to one. Lingering logind holds already stays as it is.
func (l Linger) Enable(ctx context.Context) string {
	// Leave the lingering logind holds already
	if l.Enabled(ctx) {
		return ""
	}
	// Name the administrator's step where logind leaves the lingering to one
	if _, err := l.Run(ctx, "loginctl", "--no-ask-password", "enable-linger", l.User); err != nil {
		return l.Step()
	}
	return ""
}

// Step is the administrator's step that has logind keep the user's manager running from boot.
func (l Linger) Step() string {
	return "sudo loginctl enable-linger " + l.User
}

// Grant takes the administrator's step, sudo asking for the administrator's password on the terminal.
func (l Linger) Grant(ctx context.Context) error {
	_, err := l.Run(ctx, "sudo", "loginctl", "enable-linger", l.User)
	return err
}
