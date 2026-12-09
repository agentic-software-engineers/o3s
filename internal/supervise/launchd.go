package supervise

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"
	"time"
)

// desktopStep enters the desktop login, which brings up the user's launchd domain.
const desktopStep = "log in to this Mac's desktop as this user, which starts the user's launchd domain"

// settleEvery is how often Install asks the domain whether the earlier agent has left it.
const settleEvery = 100 * time.Millisecond

// ErrStaysLoaded reports an earlier agent the user's domain keeps past the wait, which a new one waits for.
var ErrStaysLoaded = errors.New("the earlier agent stays loaded")

// labelPrefix names a home's agent in the user's domain, below the project's reverse domain name.
const labelPrefix = "io.github.agentic-software-engineers.o3s.host."

// plistTemplate is the launchd agent of a home's host process: it starts at load and again whenever the process ends
// with a failure.
var plistTemplate = template.Must(template.New("plist").Funcs(template.FuncMap{"xml": escapeXML, "key": envKey, "value": envValue}).Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>EnvironmentVariables</key>
	<dict>
{{- range .Env}}
		<key>{{key . | xml}}</key>
		<string>{{value . | xml}}</string>
{{- end}}
	</dict>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>Label</key>
	<string>{{.Label | xml}}</string>
	<key>ProcessType</key>
	<string>Background</string>
	<key>ProgramArguments</key>
	<array>
		<string>{{.Binary | xml}}</string>
{{- range .Args}}
		<string>{{. | xml}}</string>
{{- end}}
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>StandardErrorPath</key>
	<string>{{.Output | xml}}</string>
	<key>StandardOutPath</key>
	<string>{{.Output | xml}}</string>
</dict>
</plist>
`))

// Launchd runs a home's host process as an agent in the user's launchd domain, its file kept among the user's agents
// so it loads again at every login.
type Launchd struct {
	// Service is the home's host process.
	Service Service
	// Run runs launchctl.
	Run Runner
	// Agents is the user's folder of launch agents.
	Agents string
	// UID is the user's ID, which names the user's domain.
	UID int
	// Settle is how long an earlier agent may take to leave the domain, which unloads it in the background.
	Settle time.Duration
}

// Plist renders the service's launchd agent.
func Plist(s Service) []byte {
	var b bytes.Buffer
	_ = plistTemplate.Execute(&b, struct {
		Service
		Label string
	}{s, label(s)})
	return b.Bytes()
}

// Install keeps the agent among the user's agents and loads it into the user's domain, which starts it, in place of
// the earlier agent. An agent that matches and is loaded stays as it is, and a domain out of reach leaves the agent
// unwritten.
func (m Launchd) Install(ctx context.Context) error {
	plist := Plist(m.Service)
	// Leave an agent that matches the service and is loaded as it is
	if current(m.path(), plist) && m.Installed(ctx) {
		return nil
	}
	// Report a domain out of reach, with the step that brings it up
	if _, err := m.Run(ctx, "launchctl", "print", m.domain()); err != nil {
		return unavailable(desktopStep, err)
	}
	// Hand back an agent file that fails to write
	if err := write(m.path(), plist); err != nil {
		return err
	}
	_, _ = m.Run(ctx, "launchctl", "bootout", m.target())
	// Hand back an earlier agent that stays in the domain
	if err := m.settled(ctx); err != nil {
		return err
	}
	_, _ = m.Run(ctx, "launchctl", "enable", m.target())
	_, err := m.Run(ctx, "launchctl", "bootstrap", m.domain(), m.path())
	return err
}

// settled waits until the domain lets go of the earlier agent, and reports one it keeps past the wait.
func (m Launchd) settled(ctx context.Context) error {
	deadline := time.Now().Add(m.Settle)
	// Ask the domain again while it holds the agent and the wait lasts
	for {
		// Report the agent gone once the domain has let go of it
		if _, err := m.Run(ctx, "launchctl", "print", m.target()); err != nil {
			return nil
		}
		// Report the agent still loaded once the wait runs out
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: %s", ErrStaysLoaded, m.target())
		}
		t := time.NewTimer(settleEvery)
		// Wait for the next question, or stop once the context ends
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// Installed reports whether the agent's file exists and the user's domain holds it.
func (m Launchd) Installed(ctx context.Context) bool {
	// Report an agent whose file is missing as absent
	if _, err := os.Stat(m.path()); err != nil {
		return false
	}
	_, err := m.Run(ctx, "launchctl", "print", m.target())
	return err == nil
}

// Start asks the user's domain to run the agent.
func (m Launchd) Start(ctx context.Context) error {
	_, err := m.Run(ctx, "launchctl", "kickstart", m.target())
	return err
}

// Uninstall unloads the agent from the user's domain, which stops it, and deletes its file. An agent whose file is gone
// counts as removed.
func (m Launchd) Uninstall(ctx context.Context) error {
	// Unload the agent where the domain holds it
	if m.Installed(ctx) {
		// Hand back a domain that keeps the agent
		if _, err := m.Run(ctx, "launchctl", "bootout", m.target()); err != nil {
			return err
		}
	}
	return remove(m.path())
}

// path is the agent's file among the user's agents.
func (m Launchd) path() string {
	return filepath.Join(m.Agents, label(m.Service)+".plist")
}

// domain is the user's own launchd domain, the one of the login session.
func (m Launchd) domain() string {
	return "gui/" + strconv.Itoa(m.UID)
}

// target names the agent in the user's domain.
func (m Launchd) target() string {
	return m.domain() + "/" + label(m.Service)
}

// label names a home's agent, one for each home.
func label(s Service) string {
	return labelPrefix + s.Name
}

// escapeXML keeps the characters XML reserves as plain text.
func escapeXML(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// envKey is the name of a variable given as KEY=VALUE.
func envKey(kv string) string {
	k, _, _ := strings.Cut(kv, "=")
	return k
}

// envValue is the value of a variable given as KEY=VALUE.
func envValue(kv string) string {
	_, v, _ := strings.Cut(kv, "=")
	return v
}
