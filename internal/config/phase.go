package config

import (
	"fmt"
	"slices"
	"strings"
)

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

// BoundSecrets lists the name of every secret the hosts a phase needs bind for that phase, each once and sorted.
func (c Config) BoundSecrets(p Phase) []string {
	var names []string
	// Take the secrets of every host the phase needs
	for _, h := range c.Hosts {
		// Keep the secrets a host the phase needs binds for it
		if h.Needed(p) {
			names = append(names, h.SecretNamesIn(p)...)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Serves reports whether the binding's secret goes with the phase's requests, the run alone for a binding that lists
// no phase.
func (b Binding) Serves(p Phase) bool {
	return slices.Contains(phasesOf(b), p)
}

// phasesOf lists the phases a binding serves, the run alone where it lists none.
func phasesOf(b Binding) []Phase {
	// Read a binding that lists no phase as one for the run
	if len(b.Phases) == 0 {
		return []Phase{Run}
	}
	return b.Phases
}

// servingIn hands back the binding serving the phase as well, its phases in the order o3s lists them.
func servingIn(b Binding, p Phase) Binding {
	have := phasesOf(b)
	b.Phases = slices.DeleteFunc(slices.Clone(Phases), func(q Phase) bool { return q != p && !slices.Contains(have, q) })
	return withPhasesWritten(b)
}

// boundIn hands back a new binding serving the phase alone.
func boundIn(b Binding, p Phase) Binding {
	b.Phases = []Phase{p}
	return withPhasesWritten(b)
}

// withPhasesWritten leaves out the phases of a binding that serves the run alone, which a binding serves by default.
func withPhasesWritten(b Binding) Binding {
	// Leave the run's phase out, as a binding serves it by default
	if slices.Equal(b.Phases, []Phase{Run}) {
		b.Phases = nil
	}
	return b
}

// joinPhases writes the phases a binding serves as one comma-separated value.
func joinPhases(b Binding) string {
	words := make([]string, 0, len(Phases))
	// Write every phase the binding serves
	for _, p := range phasesOf(b) {
		words = append(words, string(p))
	}
	return strings.Join(words, ",")
}

// validatePhases turns away a binding that lists its phases empty, lists one twice or names one o3s lacks.
func validatePhases(b Binding) error {
	// Turn away a list of phases written empty
	if b.Phases != nil && len(b.Phases) == 0 {
		return fmt.Errorf("%w phases of %s listed empty, list build, run or both, or leave them out for the run", ErrInvalid, b.Name)
	}
	// Turn away a phase o3s lacks
	for _, p := range b.Phases {
		// Name the first phase o3s lacks
		if !slices.Contains(Phases, p) {
			return fmt.Errorf("%w phase %q of %s, want build or run", ErrInvalid, p, b.Name)
		}
	}
	// Turn away a phase listed twice
	if len(slices.Compact(slices.Sorted(slices.Values(b.Phases)))) != len(b.Phases) {
		return fmt.Errorf("%w phases of %s list one phase twice", ErrInvalid, b.Name)
	}
	return nil
}

// SecretNamesIn lists the names of the secrets a host binds for the phase, in the order it binds them.
func (h Host) SecretNamesIn(p Phase) []string {
	return secretNames(slices.DeleteFunc(slices.Clone(h.Secrets), func(b Binding) bool { return !b.Serves(p) }))
}
