package config_test

import (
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
