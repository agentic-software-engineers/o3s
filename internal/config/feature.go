package config

import (
	"fmt"
	"slices"
)

// Need opens a host for a feature and lists the feature among the host's reasons in the change's phase. A host the
// allowlist holds keeps its ports and gains the feature's, and a clash of secrets leaves it as it was.
func (c *Config) Need(by string, ch Change) error {
	// Turn away a host that breaks a rule of a single field
	if err := validate(ch); err != nil {
		return err
	}
	ch.Ports = normalPorts(ch.Ports)
	ch.Inject = normalInject(ch.Inject)
	p := phaseOf(ch)
	want := withReason(setReasons(newHost(Change{Name: ch.Name, Ports: ch.Ports, Secret: ch.Secret, Inject: ch.Inject}), Run, nil), p, by)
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
	// Turn away a secret that would take the place of the one the host carries
	if h.Secret != "" && want.Secret != "" && h.Secret != want.Secret {
		return fmt.Errorf("%w secret %s on %s, which carries %s", ErrInvalid, want.Secret, h.Name, h.Secret)
	}
	h.Ports = normalPorts(append(slices.Clone(h.Ports), want.Ports...))
	// Take the feature's secret and where it goes
	if want.Secret != "" {
		h.Secret, h.Inject = want.Secret, normalInject(append(slices.Clone(h.Inject), want.Inject...))
	}
	h = withReason(h, p, by)
	// Keep the host open for good, since a feature needs it for as long as it is installed
	h.Expires = ""
	c.Hosts[i] = h
	return nil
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
