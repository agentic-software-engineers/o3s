package supervise

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

// unitTemplate is the systemd user unit of a home's host process: a service whose start waits for its binary to run,
// restarts after a failure, and starts with the user's manager.
var unitTemplate = template.Must(template.New("unit").Funcs(template.FuncMap{"arg": execArg, "env": envArg, "value": unitValue}).Parse(`[Unit]
Description=o3s host process of the home {{.Name}}
Documentation=https://github.com/agentic-software-engineers/o3s

[Service]
{{- range .Env}}
Environment={{env .}}
{{- end}}
ExecStart={{arg .Binary}}{{range .Args}} {{arg .}}{{end}}
Restart=on-failure
RestartSec=5s
StandardError=append:{{value .Output}}
StandardOutput=append:{{value .Output}}
Type=exec
UMask=0077

[Install]
WantedBy=default.target
`))

// The steps that bring up the user's systemd manager, one for each kind of machine where it stays out of reach.
const (
	// bootStep boots a machine whose init is another system.
	bootStep = "boot this machine with systemd, whose user manager runs the host process"
	// loginStep enters a login session, whose start brings up the user's manager.
	loginStep = "run o3s in a login session of your own, a desktop or SSH login, which starts your user manager"
	// wslStep turns systemd on for a WSL distribution.
	wslStep = "run WSL 2 from the Microsoft Store, add the lines [boot] and systemd=true to /etc/wsl.conf, run wsl.exe --shutdown from Windows, and open the distribution again"
)

// Systemd runs a home's host process as a unit of the user's systemd manager, its file kept among the user's units.
type Systemd struct {
	// Service is the home's host process.
	Service Service
	// Run runs systemctl.
	Run Runner
	// Units is the user's folder of unit files, which the manager reads.
	Units string
	// Booted reports a machine whose init is systemd.
	Booted bool
	// WSL reports a distribution running in WSL.
	WSL bool
}

// Unit renders the service's systemd user unit.
func Unit(s Service) []byte {
	var b bytes.Buffer
	_ = unitTemplate.Execute(&b, s)
	return b.Bytes()
}

// Install keeps the unit among the user's units and enables it with the manager by its name, after the earlier unit has
// stopped. A unit that matches and is enabled stays as it is, and a manager that stays silent leaves
// the unit unwritten.
func (m Systemd) Install(ctx context.Context) error {
	unit := Unit(m.Service)
	// Leave a unit that matches the service and is enabled as it is
	if current(m.path(), unit) && m.Installed(ctx) {
		return nil
	}
	// Report a manager that stays silent as out of reach, with the step that brings it up
	if _, err := m.systemctl(ctx, "daemon-reload"); err != nil {
		return unavailable(m.step(), err)
	}
	// Hand back a unit file that fails to write
	if err := write(m.path(), unit); err != nil {
		return err
	}
	_, _ = m.systemctl(ctx, "disable", "--now", m.name())
	_, err := m.systemctl(ctx, "enable", m.name())
	return err
}

// Installed reports whether the manager answers that it holds the unit enabled.
func (m Systemd) Installed(ctx context.Context) bool {
	out, err := m.systemctl(ctx, "show", "--property=UnitFileState", "--value", m.name())
	return err == nil && strings.TrimSpace(string(out)) == "enabled"
}

// Start asks the manager to run the unit.
func (m Systemd) Start(ctx context.Context) error {
	_, err := m.systemctl(ctx, "start", m.name())
	return err
}

// Uninstall stops and disables the unit, whatever state the manager holds it in, and deletes its file. A unit whose file
// is gone counts as removed.
func (m Systemd) Uninstall(ctx context.Context) error {
	// Take a unit whose file is gone as removed
	if _, err := os.Stat(m.path()); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	// Hand back a manager that keeps the unit
	if _, err := m.systemctl(ctx, "disable", "--now", m.name()); err != nil {
		return err
	}
	return remove(m.path())
}

// step is the one step that brings up the user's manager on this machine.
func (m Systemd) step() string {
	// Name the login session on a machine systemd boots, which starts the user's manager
	if m.Booted {
		return loginStep
	}
	// Name WSL's own setting on a distribution in WSL
	if m.WSL {
		return wslStep
	}
	return bootStep
}

// name is the unit's name, one for each home.
func (m Systemd) name() string {
	return "o3s-host-" + m.Service.Name + ".service"
}

// path is the unit's file among the user's units.
func (m Systemd) path() string {
	return filepath.Join(m.Units, m.name())
}

// systemctl runs a command of the user's manager.
func (m Systemd) systemctl(ctx context.Context, args ...string) ([]byte, error) {
	return m.Run(ctx, "systemctl", append([]string{"--user"}, args...)...)
}

// execArg quotes a word of the command line the way systemd reads it back as the same text, its variables included.
func execArg(s string) string {
	return unitQuote(s, strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `$$`, "%", "%%"))
}

// envArg quotes an assignment the way systemd reads it back as the same text.
func envArg(s string) string {
	return unitQuote(s, strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%"))
}

// unitQuote escapes what systemd would read otherwise, and wraps a word in quotes where it holds more than plain text.
func unitQuote(s string, escapes *strings.Replacer) string {
	escaped := escapes.Replace(s)
	// Keep a plain word as it is
	if escaped == s && !strings.ContainsAny(s, " \t'") {
		return s
	}
	return `"` + escaped + `"`
}

// unitValue keeps the percent signs systemd would read as specifiers as plain text.
func unitValue(s string) string {
	return strings.ReplaceAll(s, "%", "%%")
}
