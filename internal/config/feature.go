package config

import (
	"cmp"
	"slices"
)

// Need opens a host for a feature and lists the feature among the host's reasons in the change's phase. A host the
// allowlist holds keeps its ports and gains the feature's, and a secret it carries already widens to the feature's
// sites and rules.
func (c *Config) Need(by string, ch Change) error {
	ch.Secrets = spelled(ch.Secrets)
	// Turn away a host that breaks a rule of a single field
	if err := validate(ch); err != nil {
		return err
	}
	ch.Ports = normalPorts(ch.Ports)
	p := phaseOf(ch)
	// Keep the feature's bindings open for as long as it is installed
	for i := range ch.Secrets {
		ch.Secrets[i].Expires = ""
	}
	want := setReasons(newHost(Change{Name: ch.Name, Ports: ch.Ports, Secrets: ch.Secrets, Phase: p}), p, []string{by})
	// Turn away a host whose fields contradict each other
	if err := validateHost(want); err != nil {
		return err
	}
	i := slices.IndexFunc(c.Hosts, func(h Host) bool { return h.Name == ch.Name })
	// Add a host the allowlist lacks
	if i < 0 {
		c.Hosts = append(c.Hosts, want)
		c.order()
		return nil
	}
	h := c.Hosts[i]
	h.Ports = normalPorts(append(slices.Clone(h.Ports), want.Ports...))
	h.Secrets = slices.Clone(h.Secrets)
	// Take each of the feature's secrets, widening one the host carries already
	for _, b := range want.Secrets {
		// Widen a binding the host carries, or add the feature's own
		if j, ok := h.bindingOf(b.Name); ok {
			h.Secrets[j] = widen(h.Secrets[j], b)
		} else {
			h.Secrets = append(h.Secrets, b)
		}
	}
	h = withReason(h, p, by)
	// Keep the host open for good, since a feature needs it for as long as it is installed
	h.Expires = ""
	// Turn away a host the feature's secrets leave breaking a rule
	if err := validateFields(Change{Name: h.Name, Secrets: h.Secrets}); err != nil {
		return err
	}
	// Turn away a host the feature's secrets leave contradicting itself
	if err := validateHost(h); err != nil {
		return err
	}
	c.Hosts[i] = h
	return nil
}

// widen joins two bindings of one secret, so each request either lets through goes through: their sites and helpers
// together, and their rules together, a rule left empty letting everything through.
func widen(a, b Binding) Binding {
	a.Inject = normalInject(append(slices.Clone(a.Inject), b.Inject...))
	a.Methods = either(a.Methods, b.Methods)
	a.Paths = either(a.Paths, b.Paths)
	a.Helper = sortedOnce(append(slices.Clone(a.Helper), b.Helper...))
	a.Username = cmp.Or(a.Username, b.Username)
	a.Expires = ""
	return a
}

// either joins two rules, a rule left empty letting everything through.
func either(a, b []string) []string {
	// Let everything through where either rule does
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	return sortedOnce(append(slices.Clone(a), b...))
}

// Release takes a feature off every host in every phase and hands back the hosts it drops once they are left unneeded.
func (c *Config) Release(by string) []string {
	var dropped []string
	kept := c.Hosts[:0:0]
	// Take the feature off every host
	for _, h := range c.Hosts {
		// Take the feature off every phase
		for _, p := range Phases {
			h = withoutReason(h, p, by)
		}
		// Drop a host left unneeded
		if !needed(h) {
			dropped = append(dropped, h.Name)
			continue
		}
		kept = append(kept, h)
	}
	c.Hosts = kept
	return dropped
}
