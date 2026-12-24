package config

import "slices"

// Phase is when a host's rules apply: while features build the cage's image, or while the cage runs.
type Phase string

// The phases a host serves.
const (
	Build Phase = "build"
	Run   Phase = "run"
)

// Phases lists every phase, in the order o3s shows them.
var Phases = []Phase{Build, Run}

// Reasons hands back who needs the host in a phase.
func (h Host) Reasons(p Phase) []string {
	// Read the build's reasons for the build
	if p == Build {
		return h.NeededBy.Build
	}
	return h.NeededBy.Run
}

// Needed reports whether anything needs the host in a phase.
func (h Host) Needed(p Phase) bool {
	return len(h.Reasons(p)) > 0
}

// phaseOf hands back the phase a change applies to, the run where the change leaves it empty.
func phaseOf(ch Change) Phase {
	// Apply a change to the build where it names the build
	if ch.Phase == Build {
		return Build
	}
	return Run
}

// withReason hands back the host with the reason listed once among the phase's reasons.
func withReason(h Host, p Phase, reason string) Host {
	// Keep a reason the phase lists already
	if slices.Contains(h.Reasons(p), reason) {
		return h
	}
	return setReasons(h, p, append(slices.Clone(h.Reasons(p)), reason))
}

// withoutReason hands back the host with the reason taken off the phase's reasons.
func withoutReason(h Host, p Phase, reason string) Host {
	return setReasons(h, p, slices.DeleteFunc(slices.Clone(h.Reasons(p)), func(b string) bool { return b == reason }))
}

// setReasons hands back the host with the phase's reasons replaced, a phase left without one left out.
func setReasons(h Host, p Phase, reasons []string) Host {
	// Leave a phase without a reason out
	if len(reasons) == 0 {
		reasons = nil
	}
	// Write the build's reasons for the build
	if p == Build {
		h.NeededBy.Build = reasons
		return h
	}
	h.NeededBy.Run = reasons
	return h
}

// listed reports whether every phase the host names holds reasons, each a name and each listed once.
func (n NeededBy) listed() bool {
	// Look at every phase
	for _, reasons := range [][]string{n.Build, n.Run} {
		// Pass over a phase the host leaves out
		if reasons == nil {
			continue
		}
		// Turn away a phase listed without a reason, with an empty name, or with a name listed twice
		if len(reasons) == 0 || slices.Contains(reasons, "") || len(slices.Compact(slices.Sorted(slices.Values(reasons)))) != len(reasons) {
			return false
		}
	}
	return true
}

// needed reports whether anything needs the host in any phase.
func needed(h Host) bool {
	return h.Needed(Build) || h.Needed(Run)
}

// In hands back the allowlist as one phase sees it.
func (c *Config) In(p Phase) View {
	return View{config: c, phase: p}
}

// View is the allowlist as one phase sees it, the policy that phase's proxy and DNS follow.
type View struct {
	config *Config
	phase  Phase
}

// Rule hands back the entry that lets the host through on the port over the network in the phase.
func (v View) Rule(network, host string, port int) (string, bool) {
	return v.config.Rule(v.phase, network, host, port)
}

// NameRule hands back the entry that holds the name in the phase.
func (v View) NameRule(name string) (string, bool) {
	return v.config.NameRule(v.phase, name)
}

// BoundSecrets lists the name of every secret the hosts a phase needs bind, each once and sorted.
func (c Config) BoundSecrets(p Phase) []string {
	var names []string
	// Take the secret of every host the phase needs
	for _, h := range c.Hosts {
		// Keep a secret a host the phase needs binds
		if h.Needed(p) && h.Secret != "" {
			names = append(names, h.Secret)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
