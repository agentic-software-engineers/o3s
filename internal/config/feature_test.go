package config_test

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// tool is the package of a feature the fixtures install.
const tool = fixture.Store + "/" + fixture.Feature

// A host a feature needs joins the allowlist with the feature as its reason and its defaults.
func TestNeedAddsAHostForAFeature(t *testing.T) {
	var c config.Config

	err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	want := []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}, NeededBy: &config.NeededBy{Run: []string{tool}}}}, NeededBy: config.NeededBy{Run: []string{tool}}}}
	// Require the host with its defaults and the feature as its reason
	if diff := cmp.Diff(want, c.Hosts); diff != "" {
		t.Errorf("hosts (-want +got):\n%s", diff)
	}
}

// A host the user already allows keeps its ports, gains the feature's, and lists both reasons.
func TestNeedJoinsAHostTheUserAllows(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.OtherPort}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	err := c.Need(tool, config.Change{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"body"}}}})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	want := []config.Host{{Name: fixture.Host, Ports: []int{fixture.OtherPort, fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"body"}, NeededBy: &config.NeededBy{Run: []string{tool}}}}, NeededBy: config.NeededBy{Run: []string{"user", tool}}}}
	// Require the joined host
	if diff := cmp.Diff(want, c.Hosts); diff != "" {
		t.Errorf("hosts (-want +got):\n%s", diff)
	}
}

// Needing a host twice keeps one reason for it.
func TestNeedListsAFeatureOnce(t *testing.T) {
	var c config.Config

	// Need the same host twice
	for range 2 {
		// Stop when the host is turned away
		if err := c.Need(tool, config.Change{Name: fixture.Host}); err != nil {
			t.Fatalf("Need(%s) = %v", fixture.Host, err)
		}
	}

	// Require the feature listed once
	if diff := cmp.Diff([]string{tool}, c.Hosts[0].NeededBy.Run); diff != "" {
		t.Errorf("by (-want +got):\n%s", diff)
	}
}

// A host that already carries another secret binds the feature's beside it.
func TestNeedBindsASecondSecret(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}}}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.OtherSecret, Methods: []string{fixture.Method}}}})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	want := []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}}, {Name: fixture.OtherSecret, Inject: []string{"header"}, Methods: []string{fixture.Method}, NeededBy: &config.NeededBy{Run: []string{tool}}}}
	// Require both bindings, the feature's after the user's
	if diff := cmp.Diff(want, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
}

// A secret the host and the feature both bind widens to what either lets through, a rule left empty letting
// A binding the user set keeps its rules and its end, and the feature joins who needs the binding and the host, so
// what the user set holds.
func TestNeedKeepsABindingTheUserSet(t *testing.T) {
	user := config.Binding{Name: fixture.Secret, Inject: []string{"query"}, Methods: []string{fixture.Method}, Paths: []string{fixture.PathGlob}, Expires: fixture.InAnHourText}
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, Expires: fixture.InTwoHoursText, Secrets: []config.Binding{user}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}, Methods: []string{fixture.OtherMethod}, Helper: []string{fixture.Helper}}}})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	user.NeededBy = &config.NeededBy{Run: []string{"user", tool}}
	// Require the user's rules, with the feature among who needs the binding
	if diff := cmp.Diff([]config.Binding{user}, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
	// Require the feature among the host's reasons
	if diff := cmp.Diff([]string{"user", tool}, c.Hosts[0].NeededBy.Run); diff != "" {
		t.Errorf("reasons (-want +got):\n%s", diff)
	}
}

// A binding that ends with its host keeps the end it had once a feature opens the host for good.
func TestNeedKeepsTheEndABindingTookFromItsHost(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, Expires: fixture.InAnHourText, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}}}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	want := []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}, Expires: fixture.InAnHourText, NeededBy: &config.NeededBy{Run: []string{"user", tool}}}}
	// Require the binding to end when its host would have
	if diff := cmp.Diff(want, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
}

// Releasing a feature drops its reason alone, and the binding the user set stays as it stands.
func TestReleaseKeepsABindingTheUserSet(t *testing.T) {
	user := config.Binding{Name: fixture.Secret, Inject: []string{"header"}, Methods: []string{fixture.Method}}
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{user}, NeededBy: config.NeededBy{Run: []string{"user"}}})
	// Stop when the feature's host is turned away
	if err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}}); err != nil {
		t.Fatalf("Setup: Need(%s) = %v", fixture.Host, err)
	}

	c.Release(tool)

	want := []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{user}, NeededBy: config.NeededBy{Run: []string{"user"}}}}
	// Require the host as the user left it
	if diff := cmp.Diff(want, c.Hosts); diff != "" {
		t.Errorf("hosts (-want +got):\n%s", diff)
	}
}

// A feature's secret that would show a second client certificate is turned away, and the host stays as it was.
func TestNeedTurnsAwayASecondCertificate(t *testing.T) {
	host := config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{config.Cert}}}, NeededBy: config.NeededBy{Run: []string{"user"}}}
	c := aConfigThatAllows(host)

	err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.OtherSecret, Inject: []string{config.Cert}}}})

	// Require the error that marks a broken rule
	if !errors.Is(err, config.ErrInvalid) {
		t.Errorf("Need(%s) = %v, want ErrInvalid", fixture.Host, err)
	}
	// Require the host as it was
	if diff := cmp.Diff([]config.Host{host}, c.Hosts); diff != "" {
		t.Errorf("hosts (-want +got):\n%s", diff)
	}
}

// A host a feature names in a form the allowlist lacks is turned away.
func TestNeedTurnsAwayAMalformedHost(t *testing.T) {
	var c config.Config

	err := c.Need(tool, config.Change{Name: "Example.com"})

	// Require the error that marks a broken rule
	if !errors.Is(err, config.ErrInvalid) {
		t.Errorf("Need(Example.com) = %v, want ErrInvalid", err)
	}
}

// Releasing a feature drops the hosts it alone needs and keeps the rest for their other reasons.
func TestReleaseDropsWhatTheFeatureAloneNeeds(t *testing.T) {
	c := aConfigThatAllows(
		config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{tool}}},
		config.Host{Name: fixture.OtherHost, Ports: []int{fixture.OtherPort, fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user", tool}}},
		config.Host{Name: fixture.ThirdHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
	)

	dropped := c.Release(tool)

	want := []config.Host{
		{Name: fixture.OtherHost, Ports: []int{fixture.OtherPort, fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
		{Name: fixture.ThirdHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
	}
	// Require the hosts the others still need
	if diff := cmp.Diff(want, c.Hosts); diff != "" {
		t.Errorf("hosts (-want +got):\n%s", diff)
	}
	// Require the dropped host to be named
	if diff := cmp.Diff([]string{fixture.Host}, dropped); diff != "" {
		t.Errorf("Release() (-want +got):\n%s", diff)
	}
}

// A feature binds one secret to several headers at once, with paths that cover every one of them, as one binding.
func TestNeedBindsASecretToSeveralHeaders(t *testing.T) {
	var c config.Config
	binding := config.Binding{Name: fixture.Secret, Inject: []string{fixture.HeaderSite, "header:" + fixture.OtherHeaderName, "header:" + fixture.ThirdHeaderName}, Paths: []string{fixture.PathGlob}}

	err := c.Need(tool, config.Change{Name: fixture.Host, Secrets: []config.Binding{binding}})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Need(%s) = %v", fixture.Host, err)
	}
	binding.NeededBy = &config.NeededBy{Run: []string{tool}}
	// Require the one binding with every header
	if diff := cmp.Diff([]config.Binding{binding}, c.Hosts[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
}
