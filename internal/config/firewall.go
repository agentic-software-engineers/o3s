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
	ch.Secrets = spelled(ch.Secrets)
	// Turn away a change that breaks a rule of a single field
	if err := validate(ch); err != nil {
		return nil, err
	}
	ch.Name = spelling(ch.Name)
	ch.Ports = normalPorts(ch.Ports)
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
	h, trimmed, err := closePorts(h, ch)
	// Turn away an update that closes every port a binding names
	if err != nil {
		return nil, err
	}
	diffs = append(diffs, trimmed...)
	// Turn away an update whose fields contradict each other
	if err := validateHost(h); err != nil {
		return nil, err
	}
	c.Hosts[i] = h
	return diffs, nil
}

// closePorts takes every port the host closes off each binding, and reports each binding's ports it changed. A
// binding left without a port would reach every port, so it turns the change away, naming the binding to unbind
// first. A binding whose ports the change names keeps them, and the host's rules then hold them.
func closePorts(h Host, ch Change) (Host, []Diff, error) {
	var diffs []Diff
	h.Secrets = slices.Clone(h.Secrets)
	// Keep each binding to the ports its host still opens
	for i, b := range h.Secrets {
		open := slices.DeleteFunc(slices.Clone(b.Ports), func(port int) bool { return !slices.Contains(h.Ports, port) })
		// Leave a binding alone whose ports all stay open, or whose ports the change names
		if len(open) == len(b.Ports) || slices.ContainsFunc(ch.Secrets, func(n Binding) bool { return n.Name == b.Name && len(n.Ports) > 0 }) {
			continue
		}
		// Turn away a change that closes every port the binding names
		if len(open) == 0 {
			return h, nil, fmt.Errorf("%w %s closes every port secret %s takes, %s, unbind the secret first", ErrInvalid, h.Name, b.Name, JoinPorts(b.Ports))
		}
		diffs = append(diffs, Diff{Field: "secrets." + b.Name + ".ports", Old: JoinPorts(b.Ports), New: JoinPorts(open)})
		h.Secrets[i].Ports = open
	}
	return h, diffs, nil
}

// Closes lists the ports the host allows that a port list leaves out, which a change naming the list closes, and none
// where the list is empty, as a change without ports keeps the host's.
func (h Host) Closes(ports []int) []int {
	// Keep every port where the list names none
	if len(ports) == 0 {
		return nil
	}
	var closed []int
	// Name each port the list leaves out
	for _, port := range h.Ports {
		// Keep a port the list names
		if !slices.Contains(ports, port) {
			closed = append(closed, port)
		}
	}
	return closed
}

// PortsWith lists the ports that open a host on further ports, the ones it allows with the new ones beside, each once
// and in order, so a change naming them keeps every port the host has.
func (c *Config) PortsWith(name string, ports ...int) []int {
	h, _ := c.Find(name)
	return normalPorts(append(slices.Clone(h.Ports), ports...))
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
	// Take the user and o3s off every binding, so a secret they bound leaves with them
	for _, r := range removable {
		h = withoutBindingsOf(h, r)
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
	h := withReason(Host{Name: ch.Name, Ports: ch.Ports, Expires: ch.Expires}, phaseOf(ch), user)
	// Allow the HTTPS port when the port list is empty
	if len(h.Ports) == 0 {
		h.Ports = []int{443}
	}
	h, _ = bindAll(h, ch)
	return h
}

// newBinding builds a binding from a change, placing the secret in the header where the change names no site.
func newBinding(b Binding) Binding {
	b = normalBinding(b)
	// Inject the secret into the header when the site list is empty
	if len(b.Inject) == 0 {
		b.Inject = []string{HeaderSite}
	}
	return b
}

// update applies a change to a host, and reports each field it changed.
func update(h Host, ch Change) (Host, []Diff) {
	var diffs []Diff
	// Replace the ports the change names
	if len(ch.Ports) > 0 && !slices.Equal(h.Ports, ch.Ports) {
		diffs = append(diffs, Diff{Field: "ports", Old: JoinPorts(h.Ports), New: JoinPorts(ch.Ports)})
		h.Ports = ch.Ports
	}
	// Take every secret off where the change asks
	if ch.NoSecret && len(h.Secrets) > 0 {
		diffs = append(diffs, Diff{Field: "secrets", Old: strings.Join(secretNames(h.Secrets), ",")})
		h.Secrets = nil
	}
	h, bound := bindAll(h, ch)
	diffs = append(diffs, bound...)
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
	var ended []Diff
	h, ended = endWithHost(h, ch)
	diffs = append(diffs, ended...)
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

// bindAll adds each binding a change names to a host, or replaces the rules the change names on the one it carries,
// and reports each field it changed.
func bindAll(h Host, ch Change) (Host, []Diff) {
	var diffs []Diff
	h.Secrets = slices.Clone(h.Secrets)
	// Apply every binding the change names
	for _, b := range ch.Secrets {
		i, ok := h.bindingOf(b.Name)
		// Add a binding the host lacks, with its defaults
		if !ok {
			old := strings.Join(secretNames(h.Secrets), ",")
			h.Secrets = append(h.Secrets, boundIn(newBinding(b), phaseOf(ch), user))
			diffs = append(diffs, Diff{Field: "secrets", Old: old, New: strings.Join(secretNames(h.Secrets), ",")})
			continue
		}
		var changed []Diff
		h.Secrets[i], changed = rebind(h.Secrets[i], normalBinding(b), ch)
		diffs = append(diffs, changed...)
		p := phaseOf(ch)
		before := reasonsIn(needsOf(h.Secrets[i]), p)
		h.Secrets[i] = neededIn(h.Secrets[i], p, user)
		after := reasonsIn(needsOf(h.Secrets[i]), p)
		// Report the user listed among who needs the binding in the change's phase
		if !slices.Equal(before, after) {
			diffs = append(diffs, Diff{Field: "secrets." + b.Name + ".neededBy." + string(p), Old: strings.Join(before, ","), New: strings.Join(after, ",")})
		}
	}
	return h, diffs
}

// rebind replaces the rules a binding of the change names, clears the rules the change opens to every request, ends
// the binding with its host where the change asks, and reports each field it changed.
func rebind(b, n Binding, ch Change) (Binding, []Diff) {
	var diffs []Diff
	field := "secrets." + b.Name + "."
	// Clear each rule the change opens to every request
	for _, rule := range []struct {
		name string
		have *[]string
		open bool
	}{{"methods", &b.Methods, ch.AnyMethod}, {"paths", &b.Paths, ch.AnyPath}} {
		// Clear a rule the change opens where the binding holds one
		if rule.open && len(*rule.have) > 0 {
			diffs = append(diffs, Diff{Field: field + rule.name, Old: strings.Join(*rule.have, ",")})
			*rule.have = nil
		}
	}
	// Replace each list of rules the change names
	for _, rule := range []struct {
		name string
		have *[]string
		want []string
	}{{"inject", &b.Inject, n.Inject}, {"methods", &b.Methods, n.Methods}, {"paths", &b.Paths, n.Paths}, {"helper", &b.Helper, n.Helper}} {
		// Replace a list the change names with other entries
		if len(rule.want) > 0 && !slices.Equal(*rule.have, rule.want) {
			diffs = append(diffs, Diff{Field: field + rule.name, Old: strings.Join(*rule.have, ","), New: strings.Join(rule.want, ",")})
			*rule.have = rule.want
		}
	}
	// Replace the ports the change names, reporting the ones they replace
	if len(n.Ports) > 0 && !slices.Equal(b.Ports, n.Ports) {
		diffs = append(diffs, Diff{Field: field + "ports", Old: JoinPorts(b.Ports), New: JoinPorts(n.Ports)})
		b.Ports = n.Ports
	}
	// Take a new token endpoint, reporting the one it replaces
	if n.Exchange != (Exchange{}) && n.Exchange != b.Exchange {
		diffs = append(diffs, Diff{Field: field + "exchange", Old: b.Exchange.String(), New: n.Exchange.String()})
		b.Exchange = n.Exchange
	}
	// Take a new username, reporting the one it replaces
	if n.Username != "" && n.Username != b.Username {
		diffs = append(diffs, Diff{Field: field + "username", Old: b.Username, New: n.Username})
		b.Username = n.Username
	}
	// End the binding with its host where the change asks, reporting the end time it takes off
	if ch.SecretsWithHost && b.Expires != "" {
		diffs = append(diffs, Diff{Field: field + "expires", Old: b.Expires})
		b.Expires = ""
	}
	// Take a new end time, reporting the one it replaces
	if n.Expires != "" && n.Expires != b.Expires {
		diffs = append(diffs, Diff{Field: field + "expires", Old: b.Expires, New: n.Expires})
		b.Expires = n.Expires
	}
	return b, diffs
}

// endWithHost ends every binding the change leaves unnamed with its host, where the host now closes before the
// binding's own end, and reports each end time it takes off.
func endWithHost(h Host, ch Change) (Host, []Diff) {
	var diffs []Diff
	// Look at every binding the host carries
	for i, b := range h.Secrets {
		// Pull in a binding the change leaves alone that would outlive its host
		if outlives(b.Expires, h.Expires) && !slices.ContainsFunc(ch.Secrets, func(n Binding) bool { return n.Name == b.Name }) {
			diffs = append(diffs, Diff{Field: "secrets." + b.Name + ".expires", Old: b.Expires})
			h.Secrets[i].Expires = ""
		}
	}
	return h, diffs
}

// secretNames lists the names of the secrets a host carries, in its order.
func secretNames(bs []Binding) []string {
	names := make([]string, len(bs))
	// Take every binding's name
	for i, b := range bs {
		names[i] = b.Name
	}
	return names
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
