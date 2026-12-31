// Package broker answers the cage's credential helpers with the marker of the secret a host's binding names, for the
// hosts whose binding names the helper alone, so the tools in the cage hold the marker that the proxy swaps for that
// secret under the binding's rules.
package broker

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// The helpers a binding names, as the allowlist spells them.
const (
	Docker = "docker"
	Git    = "git"
	Npm    = "npm"
	Pip    = "pip"
)

// The programs the helpers answer as, under the names their protocols look for.
const (
	// GitProgram is the helper git runs for a credential.helper named o3s.
	GitProgram = "git-credential-o3s"
	// DockerProgram is the helper docker runs for a credsStore named o3s.
	DockerProgram = "docker-credential-o3s"
)

// Where the helpers find the home's allowlist and the markers of its secrets in the cage.
const (
	// ConfigVariable names the variable that points at the home's allowlist, its place in the cage by default.
	ConfigVariable = "O3S_CONFIG_FILE"
	// ConfigFile is where the cage mounts the home's allowlist.
	ConfigFile = "/home/ubuntu/o3s/" + config.File
	// FilledVariable names the variable that points at the list of filled secrets, its place in the cage by default.
	FilledVariable = "O3S_FILLED_FILE"
	// FilledFile is where the cage mounts the list of filled secrets, each beside its marker.
	FilledFile = "/home/ubuntu/o3s/" + secrets.FilledFile
)

// Broker answers for the hosts the cage reaches by the home's allowlist at one moment.
type Broker struct {
	open    config.Config
	markers map[string]string
}

// New hands back a broker for the hosts of an allowlist the cage reaches at a moment, answering with the marker of each
// binding's secret the markers name.
func New(c config.Config, markers map[string]string, now time.Time) Broker {
	var open config.Config
	// Keep each host the cage reaches that is still open
	for _, h := range c.Hosts {
		// Keep a host the cage needs whose end time is still ahead
		if h.Needed(config.Run) && !h.Expired(now) {
			h.Secrets = slices.DeleteFunc(slices.Clone(h.Secrets), func(b config.Binding) bool { return b.Expired(now) })
			open.Hosts = append(open.Hosts, h)
		}
	}
	return Broker{open: open, markers: markers}
}

// FromEnv hands back a broker for the home's allowlist and the markers of its secrets where the cage's variables place
// them, now.
func FromEnv() (Broker, error) {
	return Load(cmp.Or(os.Getenv(ConfigVariable), ConfigFile), cmp.Or(os.Getenv(FilledVariable), FilledFile), time.Now())
}

// Load hands back a broker for the allowlist at one path and the markers of the list of filled secrets at the other, at
// a moment. A list that is yet to exist names no marker, so the cage and the host answer by the same rules.
func Load(configPath, filledPath string, now time.Time) (Broker, error) {
	data, err := os.ReadFile(configPath) //nolint:gosec // the caller names its own home's allowlist
	// Hand back an allowlist that fails to read
	if err != nil {
		return Broker{}, err
	}
	c, err := config.Parse(data)
	// Hand back an allowlist that breaks its rules
	if err != nil {
		return Broker{}, err
	}
	markers, err := secrets.ReadFilled(filledPath)
	// Hand back a list that exists and fails to read
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Broker{}, err
	}
	return New(c, markers, now), nil
}

// Hands reports whether a helper hands out a marker for a host on a port: the entry that lets the host through holds
// a binding that names the helper and takes the port, and the cage holds the marker of the binding's secret.
func (b Broker) Hands(helper, host string, port int) bool {
	_, ok := b.answer(helper, host, port)
	return ok
}

// GitCredential names what git's helper answers for a host over HTTPS: the username and the marker of the binding's
// secret. It reports whether the helper hands out a marker there.
func (b Broker) GitCredential(host string) (string, string, bool) {
	c, ok := b.answer(Git, host, impliedPort("https"))
	return c.username, c.marker, ok
}

// credential is what a helper answers with for a host: the username and the marker of the binding's secret.
type credential struct {
	username, marker string
}

// answer hands back what a helper answers with for a host on a port, by the first binding on the host's entry that
// names the helper and whose secret's marker the cage holds, and reports whether the helper hands out a marker there.
func (b Broker) answer(helper, host string, port int) (credential, bool) {
	rule, ok := b.open.Rule(config.Run, "tcp", host, port)
	// Hand out nothing for a host the cage cannot reach
	if !ok {
		return credential{}, false
	}
	h, _ := b.open.Find(rule)
	return b.answerOf(h, namesOn(helper, port))
}

// names matches the bindings that name a helper.
func names(helper string) func(config.Binding) bool {
	return func(s config.Binding) bool { return slices.Contains(s.Helper, helper) }
}

// namesOn matches the bindings that name a helper and take a port, each port of the host where they name none.
func namesOn(helper string, port int) func(config.Binding) bool {
	return func(s config.Binding) bool {
		return slices.Contains(s.Helper, helper) && (len(s.Ports) == 0 || slices.Contains(s.Ports, port))
	}
}

// answerOf hands back what a helper answers with by a host's first binding that matches and whose secret's marker the
// cage holds: its username, o3s's own where it names none, and that marker. It reports whether the host has such a
// binding.
func (b Broker) answerOf(h config.Host, match func(config.Binding) bool) (credential, bool) {
	i := slices.IndexFunc(h.Secrets, func(s config.Binding) bool { return match(s) && b.markers[s.Name] != "" })
	// Report a host without such a binding
	if i < 0 {
		return credential{}, false
	}
	s := h.Secrets[i]
	return credential{username: cmp.Or(s.Username, config.DefaultUsername), marker: b.markers[s.Name]}, true
}

// registries lists the hosts by their own names whose binding names a helper, each with its ports, leaving out the
// wildcards and ranges a tool's config cannot name.
func (b Broker) registries(helper string) []config.Host {
	var out []config.Host
	// Take each host that binds a secret for the helper
	for _, h := range b.open.Hosts {
		_, isRange := config.Range(h.Name)
		_, serves := b.answerOf(h, names(helper))
		// Take a host by its own name
		if serves && !strings.HasPrefix(h.Name, "*") && !isRange {
			out = append(out, h)
		}
	}
	return out
}

// hostPort splits a host from the port it names, and hands back the port a scheme implies where it names none.
func hostPort(hostport string, implied int) (string, int) {
	host, p, err := net.SplitHostPort(hostport)
	// Keep the whole name with the implied port where it names none
	if err != nil {
		return strings.Trim(hostport, "[]"), implied
	}
	port, err := strconv.Atoi(p)
	// Name no port at all for a port that fails to read
	if err != nil {
		return host, 0
	}
	return host, port
}

// impliedPort hands back the port a scheme implies, and zero for a scheme without HTTP headers to carry a marker in.
func impliedPort(scheme string) int {
	// Imply the port of each scheme the proxy reads headers of
	switch scheme {
	case "https":
		return 443
	case "http":
		return 80
	}
	return 0
}

// Npmrc writes npm's config, the marker of the bound secret as the token of each registry whose binding names npm on
// each port the binding takes.
func (b Broker) Npmrc() []byte {
	var out strings.Builder
	// Write each registry the helper serves
	for _, h := range b.registries(Npm) {
		var seen []string
		// Write one line for each address the registry answers on
		for _, port := range h.Ports {
			c, ok := b.answerOf(h, namesOn(Npm, port))
			// Leave out a port the binding leaves out
			if !ok {
				continue
			}
			key := "//" + h.Name + "/"
			// Name a port other than the ones a scheme implies
			if port != impliedPort("https") && port != impliedPort("http") {
				key = "//" + net.JoinHostPort(h.Name, strconv.Itoa(port)) + "/"
			}
			// Write each address once
			if !slices.Contains(seen, key) {
				seen = append(seen, key)
				fmt.Fprintf(&out, "%s:_authToken=%s\n", key, c.marker)
			}
		}
	}
	return []byte(out.String())
}

// Netrc writes pip's netrc, the username and the marker of the bound secret for each index host whose binding names
// pip.
func (b Broker) Netrc() []byte {
	var out strings.Builder
	// Write each index host the helper serves
	for _, h := range b.registries(Pip) {
		c, _ := b.answerOf(h, names(Pip))
		fmt.Fprintf(&out, "machine %s login %s password %s\n", h.Name, c.username, c.marker)
	}
	return []byte(out.String())
}
