package config_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// aHostThatBinds hands a test a host the user allows on the HTTPS port, bound to the given secrets.
func aHostThatBinds(bindings ...config.Binding) config.Host {
	return config.Host{Name: fixture.Subdomain, Ports: []int{fixture.Port}, Secrets: bindings, NeededBy: config.NeededBy{Run: []string{"user"}}}
}

// A new binding places its secret in the header and lets every request through until it names rules.
func TestAllowGivesANewBindingItsDefaults(t *testing.T) {
	c := aConfigThatAllows(aHostThatBinds())

	diffs, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret}}})

	// Stop when the binding is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	// Require the binding with the header as its one site
	if diff := cmp.Diff([]config.Binding{{Name: fixture.Secret, Inject: []string{"header"}}}, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
	// Require the report to name the bound secrets
	if diff := cmp.Diff([]config.Diff{{Field: "secrets", New: fixture.Secret}}, diffs); diff != "" {
		t.Errorf("diffs (-want +got):\n%s", diff)
	}
}

// A second secret joins the host beside the first, which keeps its rules.
func TestAllowBindsASecondSecretBesideTheFirst(t *testing.T) {
	first := config.Binding{Name: fixture.Secret, Inject: []string{"header"}, Methods: []string{fixture.Method}}
	c := aConfigThatAllows(aHostThatBinds(first))

	diffs, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.OtherSecret, Inject: []string{"query"}}}})

	// Stop when the binding is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	want := []config.Binding{first, {Name: fixture.OtherSecret, Inject: []string{"query"}}}
	// Require both bindings in the order they came
	if diff := cmp.Diff(want, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
	// Require the report to name the secrets before and after
	if diff := cmp.Diff([]config.Diff{{Field: "secrets", Old: fixture.Secret, New: fixture.Secret + "," + fixture.OtherSecret}}, diffs); diff != "" {
		t.Errorf("diffs (-want +got):\n%s", diff)
	}
}

// A change that asks for any method and any path clears both rules of the binding, and reports each.
func TestAllowClearsTheRulesAChangeOpens(t *testing.T) {
	c := aConfigThatAllows(aHostThatBinds(config.Binding{Name: fixture.Secret, Inject: []string{"header"}, Methods: []string{fixture.Method}, Paths: []string{fixture.PathGlob}}))

	diffs, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret}}, AnyMethod: true, AnyPath: true})

	// Stop when the change is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	// Require the binding without rules
	if diff := cmp.Diff([]config.Binding{{Name: fixture.Secret, Inject: []string{"header"}}}, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
	wantDiffs := []config.Diff{
		{Field: "secrets." + fixture.Secret + ".methods", Old: fixture.Method},
		{Field: "secrets." + fixture.Secret + ".paths", Old: fixture.PathGlob},
	}
	// Require each cleared rule in the report
	if diff := cmp.Diff(wantDiffs, diffs); diff != "" {
		t.Errorf("diffs (-want +got):\n%s", diff)
	}
}

// Changing a binding replaces the rules the change names, keeps the rest, and reports each one.
func TestAllowReplacesTheRulesABindingNames(t *testing.T) {
	c := aConfigThatAllows(aHostThatBinds(config.Binding{Name: fixture.Secret, Inject: []string{"header"}, Methods: []string{fixture.OtherMethod}, Helper: []string{fixture.Helper}}))

	diffs, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Methods: []string{fixture.Method}, Paths: []string{fixture.SegmentGlob, fixture.PathGlob}}}})

	// Stop when the change is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	want := []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}, Methods: []string{fixture.Method}, Paths: []string{fixture.PathGlob, fixture.SegmentGlob}, Helper: []string{fixture.Helper}}}
	// Require the named rules replaced and the others kept
	if diff := cmp.Diff(want, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
	wantDiffs := []config.Diff{
		{Field: "secrets." + fixture.Secret + ".methods", Old: fixture.OtherMethod, New: fixture.Method},
		{Field: "secrets." + fixture.Secret + ".paths", New: fixture.PathGlob + "," + fixture.SegmentGlob},
	}
	// Require each replaced rule in the report
	if diff := cmp.Diff(wantDiffs, diffs); diff != "" {
		t.Errorf("diffs (-want +got):\n%s", diff)
	}
}

// A new binding keeps the token endpoint it declares, with the spec its answer follows.
func TestAllowKeepsTheTokenEndpointABindingDeclares(t *testing.T) {
	c := aConfigThatAllows(aHostThatBinds())
	exchange := config.Exchange{Path: fixture.TokenPath, Spec: config.RegistrySpec}

	_, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: exchange}}})

	// Stop when the binding is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	// Require the endpoint on the binding
	if diff := cmp.Diff([]config.Binding{{Name: fixture.Secret, Inject: []string{"header"}, Exchange: exchange}}, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
}

// Changing a binding's token endpoint replaces it and reports the one it replaces.
func TestAllowReplacesTheTokenEndpointABindingNames(t *testing.T) {
	old := config.Exchange{Path: fixture.TokenPath, Spec: config.RegistrySpec}
	c := aConfigThatAllows(aHostThatBinds(config.Binding{Name: fixture.Secret, Inject: []string{"header"}, Exchange: old}))
	exchange := config.Exchange{Path: fixture.InsidePath, Spec: config.RegistrySpec}

	diffs, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: exchange}}})

	// Stop when the change is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	// Require the new endpoint on the binding
	if got := c.Hosts[0].Secrets[0].Exchange; got != exchange {
		t.Errorf("exchange = %+v, want %+v", got, exchange)
	}
	want := []config.Diff{{Field: "secrets." + fixture.Secret + ".exchange", Old: old.String(), New: exchange.String()}}
	// Require the replaced endpoint in the report
	if diff := cmp.Diff(want, diffs); diff != "" {
		t.Errorf("diffs (-want +got):\n%s", diff)
	}
}

// A binding keeps its methods in upper case and its header names in their canonical form, each once.
func TestAllowSpellsABindingOneWay(t *testing.T) {
	var c config.Config

	_, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"query", "header:authorization", fixture.HeaderSite}, Methods: []string{"post", fixture.Method, fixture.OtherMethod}, Helper: []string{fixture.Helper, fixture.OtherHelper, fixture.Helper}}}})

	// Stop when the binding is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	want := []config.Binding{{Name: fixture.Secret, Inject: []string{fixture.HeaderSite, "query"}, Methods: []string{fixture.Method, fixture.OtherMethod}, Helper: []string{fixture.OtherHelper, fixture.Helper}}}
	// Require the one spelling
	if diff := cmp.Diff(want, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
}

// A binding takes an end of its own within its host's time, and a change can end it with its host again.
func TestAllowEndsABindingOnItsOwnOrWithItsHost(t *testing.T) {
	host := aHostThatBinds(config.Binding{Name: fixture.Secret, Inject: []string{"header"}})
	host.Expires = fixture.InTwoHoursText
	c := aConfigThatAllows(host)
	_, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Expires: fixture.InAnHourText}}})
	// Stop when the end is turned away
	if err != nil {
		t.Fatalf("Setup: Allow(%s) = %v", fixture.Subdomain, err)
	}

	diffs, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret}}, SecretsWithHost: true})

	// Stop when the change is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	// Require the binding to end with its host
	if got := c.Hosts[0].Secrets[0].Expires; got != "" {
		t.Errorf("binding expires = %q, want it to end with its host", got)
	}
	// Require the end time taken off in the report
	if diff := cmp.Diff([]config.Diff{{Field: "secrets." + fixture.Secret + ".expires", Old: fixture.InAnHourText}}, diffs); diff != "" {
		t.Errorf("diffs (-want +got):\n%s", diff)
	}
}

// A binding that would outlive its host is turned away, and the host stays as it was.
func TestAllowTurnsAwayABindingPastItsHost(t *testing.T) {
	host := aHostThatBinds()
	host.Expires = fixture.InAnHourText
	c := aConfigThatAllows(host)

	_, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Expires: fixture.InTwoHoursText}}})

	// Require the error that marks a broken rule
	if !errors.Is(err, config.ErrInvalid) {
		t.Errorf("Allow(%s) = %v, want ErrInvalid", fixture.Subdomain, err)
	}
	// Require the host as it was
	if diff := cmp.Diff([]config.Host{host}, c.Hosts); diff != "" {
		t.Errorf("hosts (-want +got):\n%s", diff)
	}
}

// A host that closes sooner pulls in every binding that would outlive it, which then ends with the host.
func TestAllowEndsABindingWithAHostThatClosesSooner(t *testing.T) {
	c := aConfigThatAllows(aHostThatBinds(config.Binding{Name: fixture.Secret, Inject: []string{"header"}, Expires: fixture.InTwoHoursText}))

	diffs, err := c.Allow(config.Change{Name: fixture.Subdomain, Expires: fixture.InAnHourText})

	// Stop when the change is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	// Require the binding to end with its host
	if got := c.Hosts[0].Secrets[0].Expires; got != "" {
		t.Errorf("binding expires = %q, want it to end with its host", got)
	}
	wantDiffs := []config.Diff{{Field: "expires", New: fixture.InAnHourText}, {Field: "secrets." + fixture.Secret + ".expires", Old: fixture.InTwoHoursText}}
	// Require both ends in the report
	if diff := cmp.Diff(wantDiffs, diffs); diff != "" {
		t.Errorf("diffs (-want +got):\n%s", diff)
	}
}

// A secret bound twice on one host is turned away, so a change always names one binding.
func TestAllowTurnsAwayASecretBoundTwice(t *testing.T) {
	var c config.Config

	_, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{config.Cert}}, {Name: fixture.Secret, Inject: []string{"query"}}}})

	// Require the error that marks a broken rule
	if !errors.Is(err, config.ErrInvalid) {
		t.Errorf("Allow(%s) = %v, want ErrInvalid", fixture.Subdomain, err)
	}
}

// Pruning takes an ended binding off a host that stays, and names it as its secret on its host.
func TestPruneTakesAnEndedBindingOff(t *testing.T) {
	c := aConfigThatAllows(aHostThatBinds(config.Binding{Name: fixture.Secret, Inject: []string{"header"}, Expires: fixture.LongAgoText}, config.Binding{Name: fixture.OtherSecret, Inject: []string{"header"}}))

	pruned := c.Prune(fixture.Now)

	// Require the ended binding gone and the other kept
	if diff := cmp.Diff([]string{fixture.OtherSecret}, c.Hosts[0].SecretNames()); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
	// Require the binding named on its host
	if diff := cmp.Diff([]string{fixture.Secret + " on " + fixture.Subdomain}, pruned); diff != "" {
		t.Errorf("Prune() (-want +got):\n%s", diff)
	}
}

// A binding takes ports of its host alone, each once in order, and a port its host leaves closed is turned away.
func TestAllowHoldsABindingToPortsOfItsHost(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Subdomain, Ports: []int{fixture.Port, fixture.OtherPort}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	_, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Ports: []int{fixture.OtherPort, fixture.Port, fixture.OtherPort}}}})
	_, closed := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.OtherSecret, Ports: []int{fixture.ServerPort}}}})

	// Stop when the binding is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	// Require the ports each once in order
	if diff := cmp.Diff([]int{fixture.OtherPort, fixture.Port}, c.Hosts[0].Secrets[0].Ports); diff != "" {
		t.Errorf("ports (-want +got):\n%s", diff)
	}
	// Require a port the host leaves closed turned away
	if !errors.Is(closed, config.ErrInvalid) {
		t.Errorf("Allow(a port the host leaves closed) = %v, want ErrInvalid", closed)
	}
}

// A host that closes a port takes it off every binding that names it beside others, and reports each.
func TestAllowTakesAClosedPortOffEveryBinding(t *testing.T) {
	host := config.Host{Name: fixture.Subdomain, Ports: []int{fixture.OtherPort, fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}, Ports: []int{fixture.OtherPort, fixture.Port}}}, NeededBy: config.NeededBy{Run: []string{"user"}}}
	c := aConfigThatAllows(host)

	diffs, err := c.Allow(config.Change{Name: fixture.Subdomain, Ports: []int{fixture.Port}})

	// Stop when the change is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	// Require the port off the binding
	if diff := cmp.Diff([]int{fixture.Port}, c.Hosts[0].Secrets[0].Ports); diff != "" {
		t.Errorf("binding ports (-want +got):\n%s", diff)
	}
	want := config.Diff{Field: "secrets." + fixture.Secret + ".ports", Old: config.JoinPorts([]int{fixture.OtherPort, fixture.Port}), New: config.JoinPorts([]int{fixture.Port})}
	// Require the binding's ports in the report
	if !slices.Contains(diffs, want) {
		t.Errorf("diffs = %v, want %v among them", diffs, want)
	}
}

// A host that closes every port a binding names is turned away, naming the binding to unbind first, and stays as it
// was.
func TestAllowTurnsAwayClosingEveryPortOfABinding(t *testing.T) {
	host := config.Host{Name: fixture.Subdomain, Ports: []int{fixture.OtherPort, fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}, Ports: []int{fixture.OtherPort}}}, NeededBy: config.NeededBy{Run: []string{"user"}}}
	c := aConfigThatAllows(host)

	_, err := c.Allow(config.Change{Name: fixture.Subdomain, Ports: []int{fixture.Port}})

	// Require the error that names the binding to unbind
	if !errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), fixture.Secret) || !strings.Contains(err.Error(), "unbind") {
		t.Errorf("Allow(%s) = %v, want ErrInvalid naming %s to unbind", fixture.Subdomain, err, fixture.Secret)
	}
	// Require the host as it was
	if diff := cmp.Diff([]config.Host{host}, c.Hosts); diff != "" {
		t.Errorf("hosts (-want +got):\n%s", diff)
	}
}
