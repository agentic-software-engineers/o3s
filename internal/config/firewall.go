package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Diff is one field an update changed, with its value before and after.
type Diff struct {
	Field, Old, New string
}

// Allow adds or updates a host and reports each field it changed. A change that breaks a rule
// leaves the config as it was.
func (c *Config) Allow(ch Change) ([]Diff, error) {
	// Turn away a change that breaks a rule of a single field
	if err := validate(ch); err != nil {
		return nil, err
	}
	ch.Ports = normalPorts(ch.Ports)
	ch.Inject = normalInject(ch.Inject)
	i := slices.IndexFunc(c.Hosts, func(h Host) bool { return h.Name == ch.Name })
	// Add a host the allowlist lacks, with its defaults
	if i < 0 {
		h := newHost(ch)
		// Turn away a host whose fields contradict each other
		if err := validateHost(h); err != nil {
			return nil, err
		}
		c.Hosts = append(c.Hosts, h)
		c.order()
		return nil, nil
	}
	h, diffs := update(c.Hosts[i], ch)
	// Turn away an update whose fields contradict each other
	if err := validateHost(h); err != nil {
		return nil, err
	}
	c.Hosts[i] = h
	return diffs, nil
}

// Remove takes the user and o3s off a host and drops the host once it is left unneeded. It returns what still
// needs a host it keeps.
func (c *Config) Remove(name string) ([]string, error) {
	i := slices.IndexFunc(c.Hosts, func(h Host) bool { return h.Name == name })
	// Turn away a host the allowlist lacks
	if i < 0 {
		return nil, fmt.Errorf("%w %s", ErrUnknownHost, name)
	}
	h := c.Hosts[i]
	// Turn away a host its features brought, since they own it
	if !h.Removable() {
		return nil, fmt.Errorf("%s is %w: %s", name, ErrOwnedByFeatures, strings.Join(reasons(h), ", "))
	}
	// Take the user and o3s off every phase
	for _, p := range Phases {
		// Take each reason the user may take off
		for _, r := range removable {
			h = withoutReason(h, p, r)
		}
	}
	// Drop the host once it is left unneeded
	if !needed(h) {
		c.Hosts = slices.Delete(c.Hosts, i, i+1)
		return nil, nil
	}
	c.Hosts[i] = h
	return reasons(h), nil
}

// Removable reports whether the user may remove the host, which holds while the user or o3s needs it.
func (h Host) Removable() bool {
	return slices.ContainsFunc(reasons(h), func(r string) bool { return slices.Contains(removable, r) })
}

// reasons lists who needs a host in any phase, each once and in order.
func reasons(h Host) []string {
	all := append(slices.Clone(h.NeededBy.Build), h.NeededBy.Run...)
	slices.Sort(all)
	return slices.Compact(all)
}

// newHost builds a host from a change, filling what the change leaves empty with its default.
func newHost(ch Change) Host {
	h := withReason(Host{Name: ch.Name, Ports: ch.Ports, Secret: ch.Secret, Inject: ch.Inject, Expires: ch.Expires}, phaseOf(ch), user)
	// Allow the HTTPS port when the port list is empty
	if len(h.Ports) == 0 {
		h.Ports = []int{443}
	}
	// Inject a secret into the header when the site list is empty
	if h.Secret != "" && len(h.Inject) == 0 {
		h.Inject = []string{"header"}
	}
	return h
}

// update applies a change to a host, and reports each field it changed.
func update(h Host, ch Change) (Host, []Diff) {
	var diffs []Diff
	// Replace the ports the change names
	if len(ch.Ports) > 0 && !slices.Equal(h.Ports, ch.Ports) {
		diffs = append(diffs, Diff{Field: "ports", Old: JoinPorts(h.Ports), New: JoinPorts(ch.Ports)})
		h.Ports = ch.Ports
	}
	// Take the secret off with its sites where the change asks
	if ch.NoSecret && h.Secret != "" {
		diffs = append(diffs, Diff{Field: "secret", Old: h.Secret}, Diff{Field: "inject", Old: strings.Join(h.Inject, ",")})
		h.Secret, h.Inject = "", nil
	}
	// Replace the secret the change names
	if ch.Secret != "" && h.Secret != ch.Secret {
		diffs = append(diffs, Diff{Field: "secret", Old: h.Secret, New: ch.Secret})
		h.Secret = ch.Secret
	}
	inject := ch.Inject
	// Inject a newly given secret into the header when the change and the host both leave the sites empty
	if len(inject) == 0 && h.Secret != "" && len(h.Inject) == 0 {
		inject = []string{"header"}
	}
	// Replace the inject sites the change names
	if len(inject) > 0 && !slices.Equal(h.Inject, inject) {
		diffs = append(diffs, Diff{Field: "inject", Old: strings.Join(h.Inject, ","), New: strings.Join(inject, ",")})
		h.Inject = inject
	}
	// Open the host for good where the change asks, reporting the end time it takes off
	if ch.ForGood && h.Expires != "" {
		diffs = append(diffs, Diff{Field: "expires", Old: h.Expires})
		h.Expires = ""
	}
	// Take a new end time, reporting the one it replaces
	if ch.Expires != "" && ch.Expires != h.Expires {
		diffs = append(diffs, Diff{Field: "expires", Old: h.Expires, New: ch.Expires})
		h.Expires = ch.Expires
	}
	p := phaseOf(ch)
	// Make the host the user's in the change's phase as well
	if !slices.Contains(h.Reasons(p), user) {
		old := strings.Join(h.Reasons(p), ",")
		h = withReason(h, p, user)
		diffs = append(diffs, Diff{Field: fieldOf(p), Old: old, New: strings.Join(h.Reasons(p), ",")})
	}
	return h, diffs
}

// fieldOf names the field that holds a phase's reasons, as o3s.json writes it.
func fieldOf(p Phase) string {
	return "neededBy." + string(p)
}

// normalPorts sorts the ports and keeps each once.
func normalPorts(ports []int) []int {
	ports = slices.Clone(ports)
	slices.Sort(ports)
	return slices.Compact(ports)
}

// normalInject keeps each inject site once, in the order the proxy reads a request.
func normalInject(sites []string) []string {
	var out []string
	// Keep the sites in the proxy's own order
	for _, site := range injectSites {
		// Keep a site the change names
		if slices.Contains(sites, site) {
			out = append(out, site)
		}
	}
	return out
}

// JoinPorts writes ports as one comma-separated value, the way the allowlist names them.
func JoinPorts(ns []int) string {
	parts := make([]string, len(ns))
	// Write every number
	for i, n := range ns {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

// Find hands back the host of a name, and whether the allowlist holds it.
func (c *Config) Find(name string) (Host, bool) {
	i := slices.IndexFunc(c.Hosts, func(h Host) bool { return h.Name == name })
	// Report a host the allowlist lacks
	if i < 0 {
		return Host{}, false
	}
	return c.Hosts[i], true
}

// Allows reports whether the allowlist lets a host through on a port in a phase, by the host's name or by a wildcard
// above it.
func (c *Config) Allows(p Phase, host string, port int) bool {
	_, ok := c.Rule(p, host, port)
	return ok
}

// Rule hands back the entry that lets a host through on a port in a phase, the host's own name or a wildcard above it,
// and reports whether one does.
func (c *Config) Rule(p Phase, host string, port int) (string, bool) {
	// Look at every host the allowlist holds
	for _, h := range c.Hosts {
		// Take the host by its name, or by a wildcard that covers it, on a port it opens in the phase
		if h.Needed(p) && covers(h.Name, host) && slices.Contains(h.Ports, port) {
			return h.Name, true
		}
	}
	return "", false
}

// NameRule hands back the entry that holds a name on any port in a phase, the name itself or a wildcard above it, and
// reports whether one does.
func (c *Config) NameRule(p Phase, name string) (string, bool) {
	// Look at every host the allowlist holds
	for _, h := range c.Hosts {
		// Take the name by its own entry, or by a wildcard that covers it, in the phase
		if h.Needed(p) && covers(h.Name, name) {
			return h.Name, true
		}
	}
	return "", false
}

// covers reports whether an allowlist entry names the host: the entry itself, or a wildcard whose suffix the host
// ends in, its apex left out.
func covers(entry, host string) bool {
	suffix, wildcard := strings.CutPrefix(entry, "*")
	return entry == host || wildcard && strings.HasSuffix(host, suffix)
}
