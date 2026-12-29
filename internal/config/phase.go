package config

import (
	"fmt"
	"reflect"
	"slices"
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
	return reasonsIn(h.NeededBy, p)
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
	h.NeededBy = withReasonsIn(h.NeededBy, p, reasons)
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

// userRun is who needs a binding that names no one: the user, in the run alone.
func userRun() NeededBy {
	return NeededBy{Run: []string{user}}
}

// needsOf hands back who needs the binding in each phase, the user in the run alone where it names no one.
func needsOf(b Binding) NeededBy {
	// Read a binding that names no one as the user's for the run
	if b.NeededBy == nil {
		return userRun()
	}
	return *b.NeededBy
}

// reasonsIn hands back who needs the phase in the needs given.
func reasonsIn(n NeededBy, p Phase) []string {
	// Read the build's reasons for the build
	if p == Build {
		return n.Build
	}
	return n.Run
}

// withReasonsIn hands back the needs with the phase's reasons replaced, a phase left without one left out.
func withReasonsIn(n NeededBy, p Phase, reasons []string) NeededBy {
	// Leave a phase without a reason out
	if len(reasons) == 0 {
		reasons = nil
	}
	// Write the build's reasons for the build
	if p == Build {
		n.Build = reasons
		return n
	}
	n.Run = reasons
	return n
}

// Serves reports whether the binding's secret goes with the phase's requests, which holds while anyone needs the
// binding in that phase.
func (b Binding) Serves(p Phase) bool {
	return len(reasonsIn(needsOf(b), p)) > 0
}

// boundIn hands back a new binding the reason needs in the phase alone.
func boundIn(b Binding, p Phase, reason string) Binding {
	n := withReasonsIn(NeededBy{}, p, []string{reason})
	b.NeededBy = &n
	return withNeedsWritten(b)
}

// neededIn hands back the binding with the reason listed once among who needs it in the phase.
func neededIn(b Binding, p Phase, reason string) Binding {
	n := needsOf(b)
	// Keep a reason the phase lists already
	if slices.Contains(reasonsIn(n, p), reason) {
		return b
	}
	n = withReasonsIn(n, p, append(slices.Clone(reasonsIn(n, p)), reason))
	b.NeededBy = &n
	return withNeedsWritten(b)
}

// unneededBy hands back the binding with the reason taken off every phase, and reports whether anyone still needs
// it. A binding that names no one reads as the user's in the run, so only the user's leaving takes it off.
func unneededBy(b Binding, reason string) (Binding, bool) {
	n := needsOf(b)
	// Take the reason off every phase
	for _, p := range Phases {
		n = withReasonsIn(n, p, slices.DeleteFunc(slices.Clone(reasonsIn(n, p)), func(r string) bool { return r == reason }))
	}
	b.NeededBy = &n
	return withNeedsWritten(b), n.Build != nil || n.Run != nil
}

// withNeedsWritten leaves out who needs a binding the user needs in the run alone, which a binding names by default.
func withNeedsWritten(b Binding) Binding {
	// Leave the user's run out, as a binding names it by default
	if b.NeededBy != nil && b.NeededBy.Build == nil && slices.Equal(b.NeededBy.Run, userRun().Run) {
		b.NeededBy = nil
	}
	return b
}

// validateNeeds turns away a binding that names no phase, lists a phase empty, or lists a reason empty or twice.
func validateNeeds(b Binding) error {
	// Pass a binding that names no one
	if b.NeededBy == nil {
		return nil
	}
	// Turn away a binding that names no phase
	if b.NeededBy.Build == nil && b.NeededBy.Run == nil {
		return fmt.Errorf("%w neededBy of %s names no phase, name build, run or both, or leave it out for the user's run", ErrInvalid, b.Name)
	}
	// Turn away a phase listed empty, or a reason listed empty or twice
	if !b.NeededBy.listed() {
		return fmt.Errorf("%w neededBy of %s, list each phase with its reasons, each a name and each once", ErrInvalid, b.Name)
	}
	return nil
}

// SecretNamesIn lists the names of the secrets a host binds for the phase, in the order it binds them.
func (h Host) SecretNamesIn(p Phase) []string {
	return secretNames(slices.DeleteFunc(slices.Clone(h.Secrets), func(b Binding) bool { return !b.Serves(p) }))
}

// Same reports whether two hosts hold the same in value, whatever order their reasons come in and whether a binding
// names the user's run or leaves it to the default.
func (h Host) Same(o Host) bool {
	return reflect.DeepEqual(normalized(h), normalized(o))
}

// normalized hands back a copy of the host whose reasons are sorted in every phase, whose bindings each name who needs
// them, and whose every empty list reads as one left out, so two hosts alike in value compare equal.
func normalized(h Host) Host {
	h.NeededBy = sortedNeeds(h.NeededBy)
	h.Secrets = slices.Clone(h.Secrets)
	// Name who needs every binding, each phase sorted
	for i, b := range h.Secrets {
		n := sortedNeeds(needsOf(b))
		h.Secrets[i].NeededBy = &n
	}
	emptiesLeftOut(reflect.ValueOf(&h).Elem())
	return h
}

// emptiesLeftOut sets every empty list and map within the value to none, through its fields, lists and pointers, each
// copied before it changes, so the value it came from stays as it was.
func emptiesLeftOut(v reflect.Value) {
	k := v.Kind()
	// Leave out an empty list or map
	if (k == reflect.Slice || k == reflect.Map) && v.Len() == 0 {
		v.SetZero()
		return
	}
	// Follow every element of a list, through a copy
	if k == reflect.Slice {
		c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(c, v)
		v.Set(c)
		// Follow each element in turn
		for i := range c.Len() {
			emptiesLeftOut(c.Index(i))
		}
		return
	}
	// Follow what a pointer points at, through a copy
	if k == reflect.Pointer && !v.IsNil() {
		c := reflect.New(v.Type().Elem())
		c.Elem().Set(v.Elem())
		v.Set(c)
		emptiesLeftOut(c.Elem())
		return
	}
	// Follow every field of a struct the value lets change
	if k == reflect.Struct {
		// Follow each field within reach
		for _, f := range v.Fields() {
			// Pass over a field that stays out of reach
			if f.CanSet() {
				emptiesLeftOut(f)
			}
		}
	}
}

// sortedNeeds hands back the needs with every phase's reasons sorted, a phase without one left out.
func sortedNeeds(n NeededBy) NeededBy {
	// Sort every phase's reasons
	for _, p := range Phases {
		n = withReasonsIn(n, p, slices.Sorted(slices.Values(reasonsIn(n, p))))
	}
	return n
}
