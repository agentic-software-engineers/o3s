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
		return h.BuildBy
	}
	return h.By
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

// setReasons hands back the host with the phase's reasons replaced, in the shape o3s writes: the run's as a list
// that may stay empty, and the build's left out while empty.
func setReasons(h Host, p Phase, reasons []string) Host {
	// Write the build's reasons, left out while empty
	if p == Build {
		h.BuildBy = reasons
		// Leave an empty build list out
		if len(h.BuildBy) == 0 {
			h.BuildBy = nil
		}
		return h
	}
	h.By = reasons
	// Write an empty run list as a list
	if h.By == nil {
		h.By = []string{}
	}
	return h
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

// Allows reports whether the phase lets the host through on the port.
func (v View) Allows(host string, port int) bool {
	return v.config.Allows(v.phase, host, port)
}

// Lists reports whether the phase holds the name.
func (v View) Lists(name string) bool {
	return v.config.Lists(v.phase, name)
}
