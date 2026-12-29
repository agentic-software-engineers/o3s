package config_test

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A host a feature needs while it builds lists the feature among its build reasons alone.
func TestNeedForTheBuildListsABuildReason(t *testing.T) {
	var c config.Config

	err := c.Need(tool, config.Change{Name: fixture.Host, Phase: config.Build})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	want := []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{tool}}}}
	// Require the host with the feature among its build reasons
	if diff := cmp.Diff(want, c.Hosts); diff != "" {
		t.Errorf("hosts (-want +got):\n%s", diff)
	}
}

// A host the cage needs and a feature's build needs too keeps both reasons apart.
func TestNeedForTheBuildJoinsARunHost(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	err := c.Need(tool, config.Change{Name: fixture.Host, Ports: []int{fixture.OtherPort}, Phase: config.Build})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	want := []config.Host{{Name: fixture.Host, Ports: []int{fixture.OtherPort, fixture.Port}, NeededBy: config.NeededBy{Build: []string{tool}, Run: []string{"user"}}}}
	// Require the joined host with each reason in its phase
	if diff := cmp.Diff(want, c.Hosts); diff != "" {
		t.Errorf("hosts (-want +got):\n%s", diff)
	}
}

// Each phase admits the hosts that phase needs, and the other phase's hosts stay closed to it.
func TestAllowsKeepsEachPhaseToItsOwnHosts(t *testing.T) {
	c := aConfigThatAllows(
		config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
		config.Host{Name: fixture.OtherHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{tool}}},
	)

	got := map[string][2]bool{}
	// Ask each phase about each host
	for _, name := range []string{fixture.Host, fixture.OtherHost} {
		got[name] = [2]bool{c.Allows(config.Build, name, fixture.Port), c.Allows(config.Run, name, fixture.Port)}
	}

	want := map[string][2]bool{fixture.Host: {false, true}, fixture.OtherHost: {true, false}}
	// Require each host open in its own phase alone
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("allowed by build and run (-want +got):\n%s", diff)
	}
}

// Each phase lists the names that phase needs.
func TestNameRuleKeepsEachPhaseToItsOwnHosts(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.OtherHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{tool}}})

	_, build := c.NameRule(config.Build, fixture.OtherHost)
	_, run := c.NameRule(config.Run, fixture.OtherHost)

	// Require the name listed for the build and left out of the run
	if !build || run {
		t.Errorf("NameRule(build, run) = %v, %v, want true, false", build, run)
	}
}

// Releasing a feature takes it off both phases and drops a host left unneeded in either.
func TestReleaseTakesAFeatureOffBothPhases(t *testing.T) {
	c := aConfigThatAllows(
		config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{tool}, Run: []string{"user"}}},
		config.Host{Name: fixture.OtherHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{tool}}},
	)

	dropped := c.Release(tool)

	want := []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}}}
	// Require the shared host kept for the user and the build-only host dropped
	if diff := cmp.Diff(want, c.Hosts); diff != "" || !cmp.Equal(dropped, []string{fixture.OtherHost}) {
		t.Errorf("Release() dropped %v, hosts (-want +got):\n%s", dropped, diff)
	}
}

// The user can open a host for the build alone.
func TestAllowForTheBuildAddsTheUserToTheBuild(t *testing.T) {
	var c config.Config

	_, err := c.Allow(config.Change{Name: fixture.Host, Phase: config.Build})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Host, err)
	}
	want := []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{"user"}}}}
	// Require the host open for the build alone
	if diff := cmp.Diff(want, c.Hosts); diff != "" {
		t.Errorf("hosts (-want +got):\n%s", diff)
	}
}

// Removing a host takes the user off both phases and keeps what a feature still needs.
func TestRemoveTakesTheUserOffBothPhases(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{"user", tool}, Run: []string{"user"}}})

	left, err := c.Remove(fixture.Host)

	want := []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{tool}}}}
	// Require the host kept for the feature's build
	if diff := cmp.Diff(want, c.Hosts); err != nil || diff != "" || !cmp.Equal(left, []string{tool}) {
		t.Errorf("Remove() = %v, %v, hosts (-want +got):\n%s", left, err, diff)
	}
}

// The secrets a phase binds are every one its hosts bind, each once and sorted, apart from the other phase's.
func TestBoundSecretsListsThePhasesSecretsOnce(t *testing.T) {
	c := config.New()
	_, _ = c.Allow(config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.OtherSecret}}})
	_, _ = c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.OtherSecret}}})
	_, _ = c.Allow(config.Change{Name: fixture.ThirdHost, Secrets: []config.Binding{{Name: fixture.Secret}, {Name: fixture.OtherSecret}}})
	_, _ = c.Allow(config.Change{Name: fixture.OtherHost, Secrets: []config.Binding{{Name: fixture.NewSecret}}, Phase: config.Build})

	got := c.BoundSecrets(config.Run)

	// Require the run's secrets, each once and sorted
	if diff := cmp.Diff([]string{fixture.Secret, fixture.OtherSecret}, got); diff != "" {
		t.Errorf("BoundSecrets(run) (-want +got):\n%s", diff)
	}
}

// A secret a feature declares on a host it needs while it builds is bound for the build alone.
func TestNeedForTheBuildBindsTheSecretForTheBuild(t *testing.T) {
	var c config.Config

	err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}, Phase: config.Build})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	want := []config.Binding{{Name: fixture.Secret, Inject: []string{config.HeaderSite}, NeededBy: &config.NeededBy{Build: []string{tool}}}}
	// Require the binding for the build alone
	if diff := cmp.Diff(want, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
}

// A host a feature needs while it builds without a secret, and while it runs with one, binds the secret for the run
// alone, so the build never carries it.
func TestNeedKeepsARunSecretOutOfTheBuild(t *testing.T) {
	var c config.Config
	// Stop when the build's host is turned away
	if err := c.Need(tool, config.Change{Name: fixture.Host, Phase: config.Build}); err != nil {
		t.Fatalf("Setup: Need(%s) = %v", fixture.Host, err)
	}

	err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}})

	// Stop when the run's host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	got := [2]bool{c.Hosts[0].Secrets[0].Serves(config.Build), c.Hosts[0].Secrets[0].Serves(config.Run)}
	// Require the secret for the run alone
	if got != [2]bool{false, true} {
		t.Errorf("binding serves build, run = %v, want false, true", got)
	}
}

// A secret a feature declares in both phases is bound once, for both.
func TestNeedInBothPhasesBindsTheSecretForBoth(t *testing.T) {
	var c config.Config
	// Stop when the run's host is turned away
	if err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}}); err != nil {
		t.Fatalf("Setup: Need(%s) = %v", fixture.Host, err)
	}

	err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}, Phase: config.Build})

	// Stop when the build's host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	want := []config.Binding{{Name: fixture.Secret, Inject: []string{config.HeaderSite}, NeededBy: &config.NeededBy{Build: []string{tool}, Run: []string{tool}}}}
	// Require one binding for both phases
	if diff := cmp.Diff(want, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
}

// A binding the user set for the run keeps its rules and serves the build too once a feature's build declares it.
func TestNeedForTheBuildWidensAUsersBinding(t *testing.T) {
	user := config.Binding{Name: fixture.Secret, Inject: []string{"query"}, Methods: []string{fixture.Method}}
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{user}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret, Methods: []string{fixture.OtherMethod}}}, Phase: config.Build})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	user.NeededBy = &config.NeededBy{Build: []string{tool}, Run: []string{"user"}}
	// Require the user's rules for both phases
	if diff := cmp.Diff([]config.Binding{user}, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
}

// The user can bind a secret for the build alone.
func TestAllowForTheBuildBindsTheSecretForTheBuild(t *testing.T) {
	var c config.Config

	_, err := c.Allow(config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}, Phase: config.Build})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Host, err)
	}
	want := []config.Binding{{Name: fixture.Secret, Inject: []string{config.HeaderSite}, NeededBy: &config.NeededBy{Build: []string{"user"}}}}
	// Require the binding for the build alone
	if diff := cmp.Diff(want, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
}

// Binding a secret for the run that the host binds for the build widens the binding to both phases, and names the
// change.
func TestAllowForTheRunWidensABuildBinding(t *testing.T) {
	var c config.Config
	// Stop when the build's binding is turned away
	if _, err := c.Allow(config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}, Phase: config.Build}); err != nil {
		t.Fatalf("Setup: Allow(%s) = %v", fixture.Host, err)
	}

	diffs, err := c.Allow(config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Host, err)
	}
	want := []config.Diff{{Field: "secrets." + fixture.Secret + ".neededBy.run", New: "user"}, {Field: "neededBy.run", New: "user"}}
	// Require the binding widened to both phases
	if diff := cmp.Diff(want, diffs); diff != "" || !c.Hosts[0].Secrets[0].Serves(config.Build) || !c.Hosts[0].Secrets[0].Serves(config.Run) {
		t.Errorf("Allow(%s) (-want +got):\n%s\nsecrets %+v", fixture.Host, diff, c.Hosts[0].Secrets)
	}
}

// A binding serves the phases that list a reason, and the run alone where it names no one.
func TestBindingServesThePhasesThatNeedIt(t *testing.T) {
	bindings := map[string]config.Binding{
		"none listed": {Name: fixture.Secret},
		"build":       {Name: fixture.Secret, NeededBy: &config.NeededBy{Build: []string{tool}}},
		"run":         {Name: fixture.Secret, NeededBy: &config.NeededBy{Run: []string{tool}}},
		"both":        {Name: fixture.Secret, NeededBy: &config.NeededBy{Build: []string{tool}, Run: []string{"user"}}},
	}

	got := map[string][2]bool{}
	// Ask every binding about each phase
	for name, b := range bindings {
		got[name] = [2]bool{b.Serves(config.Build), b.Serves(config.Run)}
	}

	want := map[string][2]bool{"none listed": {false, true}, "build": {true, false}, "run": {false, true}, "both": {true, true}}
	// Require each binding in the phases that need it
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("serves build, run (-want +got):\n%s", diff)
	}
}

// The secrets a phase binds leave out a binding of the other phase on a host both phases need.
func TestBoundSecretsLeavesOutTheOtherPhasesBinding(t *testing.T) {
	c := config.New()
	_, _ = c.Allow(config.Change{Name: fixture.Host, Phase: config.Build})
	_, _ = c.Allow(config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}})

	got := [2][]string{c.BoundSecrets(config.Build), c.BoundSecrets(config.Run)}

	// Require the secret in the run alone
	if diff := cmp.Diff([2][]string{nil, {fixture.Secret}}, got); diff != "" {
		t.Errorf("BoundSecrets(build, run) (-want +got):\n%s", diff)
	}
}

// Releasing a feature that widened the user's run binding to the build narrows the binding back to the run, so the
// build no longer carries the secret while the user still needs the host in the build without it.
func TestReleaseNarrowsABindingAFeatureWidened(t *testing.T) {
	c := config.New()
	_, _ = c.Allow(config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}})
	_, _ = c.Allow(config.Change{Name: fixture.Host, Phase: config.Build})
	// Stop when the feature's host is turned away
	if err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}, Phase: config.Build}); err != nil {
		t.Fatalf("Setup: Need(%s) = %v", fixture.Host, err)
	}

	c.Release(tool)

	got := [2][]string{c.BoundSecrets(config.Build), c.BoundSecrets(config.Run)}
	i := slices.IndexFunc(c.Hosts, func(h config.Host) bool { return h.Name == fixture.Host })
	// Require the secret in the run alone, with the host still open for the build
	if diff := cmp.Diff([2][]string{nil, {fixture.Secret}}, got); diff != "" || i < 0 || !c.Hosts[i].Needed(config.Build) {
		t.Errorf("BoundSecrets(build, run) (-want +got):\n%s\nhosts %+v", diff, c.Hosts)
	}
}

// Releasing a feature drops a binding the feature alone asked for, while the host stays for the user.
func TestReleaseDropsABindingOnlyTheFeatureAskedFor(t *testing.T) {
	c := config.New()
	_, _ = c.Allow(config.Change{Name: fixture.Host})
	// Stop when the feature's host is turned away
	if err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}, Phase: config.Build}); err != nil {
		t.Fatalf("Setup: Need(%s) = %v", fixture.Host, err)
	}

	dropped := c.Release(tool)

	i := slices.IndexFunc(c.Hosts, func(h config.Host) bool { return h.Name == fixture.Host })
	// Require the host kept without the feature's binding
	if i < 0 || len(dropped) != 0 || len(c.Hosts[i].Secrets) != 0 {
		t.Errorf("Release() dropped %v, hosts %+v, want %s kept without a binding", dropped, c.Hosts, fixture.Host)
	}
}

// Two hosts alike in value are the same, whatever order their reasons come in and whether a binding names the user's
// run or leaves it to the default.
func TestHostsAlikeInValueAreTheSame(t *testing.T) {
	feature := fixture.Store + "/" + fixture.Feature
	a := config.Host{
		Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{feature, "user"}, Run: []string{"user"}},
		Secrets: []config.Binding{{Name: fixture.Secret}, {Name: fixture.Secret + "_B", NeededBy: &config.NeededBy{Build: []string{feature, "user"}}}},
	}
	b := config.Host{
		Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{"user", feature}, Run: []string{"user"}},
		Secrets: []config.Binding{{Name: fixture.Secret, NeededBy: &config.NeededBy{Run: []string{"user"}}}, {Name: fixture.Secret + "_B", NeededBy: &config.NeededBy{Build: []string{"user", feature}}}},
	}

	same := a.Same(b)

	// Require the two hosts the same
	if !same {
		t.Errorf("Same(%+v, %+v) = false, want true", a, b)
	}
}

// Two hosts whose bindings differ in who needs them are not the same.
func TestHostsWhoseBindingsServeOtherPhasesDiffer(t *testing.T) {
	a := config.Host{Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}, Secrets: []config.Binding{{Name: fixture.Secret}}}
	b := a
	b.Secrets = []config.Binding{{Name: fixture.Secret, NeededBy: &config.NeededBy{Build: []string{"user"}}}}

	same := a.Same(b)

	// Require the two hosts told apart
	if same {
		t.Errorf("Same(%+v, %+v) = true, want false", a, b)
	}
}

// Two hosts that differ only in an empty list against one left out are the same, in the host as in its bindings.
func TestHostsWhoseListsAreEmptyOrLeftOutAreTheSame(t *testing.T) {
	a := config.Host{Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{}, Methods: []string{}}}}
	b := config.Host{Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}, Secrets: []config.Binding{{Name: fixture.Secret}}}
	c := config.Host{Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}, Secrets: []config.Binding{}}
	d := config.Host{Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}}

	bindings, hosts := a.Same(b), c.Same(d)

	// Require an empty list and one left out the same
	if !bindings || !hosts {
		t.Errorf("Same with empty binding lists = %t, with an empty secrets list = %t, want both true", bindings, hosts)
	}
}
