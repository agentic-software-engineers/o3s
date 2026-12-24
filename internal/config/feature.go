package config

import (
	"cmp"
	"slices"
)

// Need opens a host for a feature and lists the feature among the host's reasons in the change's phase. A host the
// allowlist holds keeps its ports and gains the feature's, and a binding it holds already stays exactly as it stands,
// its rules and its end, so what the user set holds. The feature's own rules shape a binding it
// adds.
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
	// Turn away a host whose fields contradict each other or that binds a sign-in outside a header
	if err := cmp.Or(validateHost(want), c.signInSites(want)); err != nil {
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
	// Keep the end every binding took from its host, as the host now stays open for good
	for j := range h.Secrets {
		h.Secrets[j].Expires = cmp.Or(h.Secrets[j].Expires, h.Expires)
	}
	// Add each of the feature's secrets the host lacks, keeping every binding it holds as it stands
	for _, b := range want.Secrets {
		// Add a binding the host lacks
		if _, ok := h.bindingOf(b.Name); !ok {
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

// Release takes a feature off every host in every phase and off every sign-in, and hands back the hosts it drops once
// they are left unneeded.
func (c *Config) Release(by string) []string {
	c.releaseOAuth(by)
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
