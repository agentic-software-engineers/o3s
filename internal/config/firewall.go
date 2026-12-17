package config

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Diff is one field an update changed, with its value before and after.
type Diff struct {
	Field, Old, New string
}

// Allow adds or updates a host and reports each field it changed, a range under its first address. A change that breaks
// a rule leaves the config as it was.
func (c *Config) Allow(ch Change) ([]Diff, error) {
	// Turn away a change that breaks a rule of a single field
	if err := validate(ch); err != nil {
		return nil, err
	}
	ch.Name = spelling(ch.Name)
	ch.Ports = normalPorts(ch.Ports)
	ch.Inject = normalInject(ch.Inject)
	i := c.index(ch.Name)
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

// Remove takes the user and o3s off a host and drops the host once it is left unneeded, and drops an entry no rule
// opens whole, as it lets nothing through. It returns what still needs a host it keeps.
func (c *Config) Remove(name string) ([]string, error) {
	i := c.index(name)
	// Turn away a host the allowlist lacks
	if i < 0 {
		return nil, fmt.Errorf("%w %s", ErrUnknownHost, name)
	}
	h := c.Hosts[i]
	// Drop an entry no rule opens, whoever needs it
	if checkOpen(h.Name) != nil {
		c.Hosts = slices.Delete(c.Hosts, i, i+1)
		return nil, nil
	}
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

// Find hands back the host of a name, a range in any spelling, and whether the allowlist holds it.
func (c *Config) Find(name string) (Host, bool) {
	i := c.index(name)
	// Report a host the allowlist lacks
	if i < 0 {
		return Host{}, false
	}
	return c.Hosts[i], true
}

// index finds the place of the host a name spells, a range by the addresses it covers, or -1 where the allowlist lacks it.
func (c *Config) index(name string) int {
	want := spelling(name)
	return slices.IndexFunc(c.Hosts, func(h Host) bool { return spelling(h.Name) == want })
}

// Allows reports whether the allowlist lets a host's streams through on a port in a phase, a name by its own entry or a
// wildcard above it, and an address by a range that holds it.
func (c *Config) Allows(p Phase, host string, port int) bool {
	_, ok := c.Rule(p, "tcp", host, port)
	return ok
}

// Rule hands back the entry that lets a host through on a port in a phase over the network, tcp or udp, the closest
// of those that cover it: a name's own entry, then the nearest wildcard above it, and the narrowest address or range
// that holds an address. It reports whether one does.
func (c *Config) Rule(p Phase, network, host string, port int) (string, bool) {
	addr, err := netip.ParseAddr(host)
	return c.closest(func(h Host) int {
		// Pass over an entry the phase leaves out, that keeps the port shut, or that keeps datagrams out
		if !h.Needed(p) || !slices.Contains(h.Ports, port) || network == "udp" && !h.UDP {
			return -1
		}
		// Match an address by the ranges alone, an IPv4-mapped one by the address it wraps
		if err == nil {
			return width(h.Name, addr.Unmap())
		}
		return nearness(h.Name, host)
	})
}

// NameRule hands back the entry that holds a name on any port in a phase, its own entry or else the nearest wildcard
// above it, and reports whether one does.
func (c *Config) NameRule(p Phase, name string) (string, bool) {
	return c.closest(func(h Host) int {
		// Pass over an entry the phase leaves out
		if !h.Needed(p) {
			return -1
		}
		return nearness(h.Name, name)
	})
}

// closest hands back the entry that ranks highest, the first in the allowlist's order among equals, and reports whether
// any ranks at all, an entry that covers nothing ranking below zero.
func (c *Config) closest(rank func(Host) int) (string, bool) {
	rule, top := "", -1
	// Look at every host the allowlist holds
	for _, h := range c.Hosts {
		// Take an entry that ranks above the best so far
		if r := rank(h); r > top {
			rule, top = h.Name, r
		}
	}
	return rule, top >= 0
}

// width ranks an address or range by how narrowly it holds an address, by the bits it fixes, and ranks every other
// entry below zero.
func width(entry string, addr netip.Addr) int {
	r, ok := Range(entry)
	// Rank a range that holds the address by its width
	if ok && r.Contains(addr) {
		return r.Bits()
	}
	return -1
}

// nearness ranks how closely an entry names a host: its own name above every wildcard, a nearer wildcard, with a longer
// suffix, above a farther one, and every other entry below zero. A wildcard leaves its apex out.
func nearness(entry, host string) int {
	// Rank the host's own name highest
	if entry == host {
		return len(host) + 1
	}
	suffix, wildcard := strings.CutPrefix(entry, "*")
	// Rank a wildcard whose suffix the host ends in by the suffix's length
	if wildcard && strings.HasSuffix(host, suffix) {
		return len(suffix)
	}
	return -1
}
