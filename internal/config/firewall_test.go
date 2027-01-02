package config_test

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// aConfigThatAllows hands a test a config holding the given hosts.
func aConfigThatAllows(hosts ...config.Host) config.Config {
	return config.Config{Hosts: hosts}
}

// A new host takes the default port, the header for its secret, and the user as the one who needs it.
func TestAllowGivesANewHostItsDefaults(t *testing.T) {
	var c config.Config

	diffs, err := c.Allow(config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret}}})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v, want it allowed", fixture.Subdomain, err)
	}
	want := []config.Host{{Name: fixture.Subdomain, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}}}, NeededBy: config.NeededBy{Run: []string{"user"}}}}
	// Require the defaults on the new host
	if diff := cmp.Diff(want, c.Hosts); diff != "" {
		t.Errorf("Allow(%s) hosts (-want +got):\n%s", fixture.Subdomain, diff)
	}
	// Require a new host to report an empty list of changed fields
	if len(diffs) != 0 {
		t.Errorf("Allow(%s) diffs = %v, want none for a new host", fixture.Subdomain, diffs)
	}
}

// Ports arrive deduplicated and in order, whatever order they were given in.
func TestAllowOrdersAndDeduplicatesPorts(t *testing.T) {
	var c config.Config

	_, err := c.Allow(config.Change{Name: fixture.Host, Ports: []int{fixture.Port, fixture.OtherPort, fixture.Port}})

	// Stop when the host is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Host, err)
	}
	// Require each port once, in order
	if diff := cmp.Diff([]int{fixture.OtherPort, fixture.Port}, c.Hosts[0].Ports); diff != "" {
		t.Errorf("Allow(%s) ports (-want +got):\n%s", fixture.Host, diff)
	}
}

// Updating a host replaces the fields given as a whole, keeps the rest, and reports each change.
func TestAllowUpdatesTheFieldsGivenAndKeepsTheRest(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Subdomain, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}}}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	diffs, err := c.Allow(config.Change{Name: fixture.Subdomain, Ports: []int{fixture.Port, 8443}})

	// Stop when the update is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	want := []config.Host{{Name: fixture.Subdomain, Ports: []int{fixture.Port, 8443}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}}}, NeededBy: config.NeededBy{Run: []string{"user"}}}}
	// Require the new ports beside the kept secret and inject sites
	if diff := cmp.Diff(want, c.Hosts); diff != "" {
		t.Errorf("Allow(%s) hosts (-want +got):\n%s", fixture.Subdomain, diff)
	}
	// Require the ports, and the ports alone, in the report
	if diff := cmp.Diff([]config.Diff{{Field: "ports", Old: strconv.Itoa(fixture.Port), New: fmt.Sprintf("%d,8443", fixture.Port)}}, diffs); diff != "" {
		t.Errorf("Allow(%s) diffs (-want +got):\n%s", fixture.Subdomain, diff)
	}
}

// A port list closes each port the host allows that it leaves out, and closes none where it keeps them all or names
// no port.
func TestClosesNamesThePortsAListLeavesOut(t *testing.T) {
	h := config.Host{Name: fixture.Host, Ports: []int{fixture.OtherPort, fixture.Port}}

	for _, c := range []struct {
		name  string
		ports []int
		want  []int
	}{
		{name: "a port left out", ports: []int{fixture.Port}, want: []int{fixture.OtherPort}},
		{name: "every port kept", ports: []int{fixture.Port, fixture.ServerPort, fixture.OtherPort}},
		{name: "no port named"},
	} {
		// Require the ports the list closes, each case on its own
		t.Run(c.name, func(t *testing.T) {
			// Require each port the list leaves out, and none beside
			if diff := cmp.Diff(c.want, h.Closes(c.ports)); diff != "" {
				t.Errorf("Closes(%v) (-want +got):\n%s", c.ports, diff)
			}
		})
	}
}

// The ports that open a host further are the ones it allows with the new ones beside, each once and in order, and the
// new ones alone for a host the allowlist lacks.
func TestPortsWithKeepsThePortsAHostAllows(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.Port}})

	// Require the host's port beside the new one
	if diff := cmp.Diff([]int{fixture.OtherPort, fixture.Port}, c.PortsWith(fixture.Host, fixture.OtherPort, fixture.Port)); diff != "" {
		t.Errorf("PortsWith(%s) (-want +got):\n%s", fixture.Host, diff)
	}
	// Require the new port alone for a host the allowlist lacks
	if diff := cmp.Diff([]int{fixture.OtherPort}, c.PortsWith(fixture.OtherHost, fixture.OtherPort)); diff != "" {
		t.Errorf("PortsWith(%s) (-want +got):\n%s", fixture.OtherHost, diff)
	}
}

// Updating a host a feature brought makes it the user's as well, so removing the feature keeps it.
func TestAllowAddsTheUserToAFeaturesHost(t *testing.T) {
	feature := fixture.Store + "/" + fixture.Feature
	c := aConfigThatAllows(config.Host{Name: fixture.OtherHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{feature}}})

	diffs, err := c.Allow(config.Change{Name: fixture.OtherHost})

	// Stop when the update is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.OtherHost, err)
	}
	// Require the user beside the feature
	if diff := cmp.Diff([]string{feature, "user"}, c.Hosts[0].NeededBy.Run); diff != "" {
		t.Errorf("Allow(%s) by (-want +got):\n%s", fixture.OtherHost, diff)
	}
	// Require the report to show who needs the host now
	if diff := cmp.Diff([]config.Diff{{Field: "neededBy.run", Old: feature, New: feature + ",user"}}, diffs); diff != "" {
		t.Errorf("Allow(%s) diffs (-want +got):\n%s", fixture.OtherHost, diff)
	}
}

// Hosts follow their apex domain, the apex before its subdomains, with IPs and ranges last.
func TestAllowOrdersHostsByApex(t *testing.T) {
	var c config.Config
	names := []string{fixture.Range, fixture.OtherWildcard, fixture.Subdomain, fixture.OtherHost, fixture.Address, fixture.Host}

	// Allow every host, in an order the config has to put right
	for _, name := range names {
		// Stop when a host is turned away
		if _, err := c.Allow(config.Change{Name: name}); err != nil {
			t.Fatalf("Allow(%q) = %v", name, err)
		}
	}

	got := make([]string, 0, len(c.Hosts))
	// Read back the order the config holds
	for _, h := range c.Hosts {
		got = append(got, h.Name)
	}
	want := []string{fixture.Host, fixture.Subdomain, fixture.OtherHost, fixture.OtherWildcard, fixture.Address, fixture.Range}
	// Require the apex order
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("host order (-want +got):\n%s", diff)
	}
}

// Removing a host the user alone needs takes it off the allowlist.
func TestRemoveDropsAHostTheUserAloneNeeds(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.OtherPort, fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	kept, err := c.Remove(fixture.Host)

	// Stop when the removal is turned away
	if err != nil {
		t.Fatalf("Remove(%s) = %v", fixture.Host, err)
	}
	// Require the host gone
	if len(c.Hosts) != 0 || kept != nil {
		t.Errorf("Remove(%s) = kept %v, hosts %v, want the host gone", fixture.Host, kept, c.Hosts)
	}
}

// Removing a host a feature still needs keeps it, and names the feature.
func TestRemoveKeepsAHostAFeatureStillNeeds(t *testing.T) {
	feature := fixture.Store + "/" + fixture.Feature
	c := aConfigThatAllows(config.Host{Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{feature, "user"}}})

	kept, err := c.Remove(fixture.Subdomain)

	// Stop when the removal is turned away
	if err != nil {
		t.Fatalf("Remove(%s) = %v", fixture.Subdomain, err)
	}
	// Require the feature named as the one still in need
	if diff := cmp.Diff([]string{feature}, kept); diff != "" {
		t.Errorf("Remove(%s) kept (-want +got):\n%s", fixture.Subdomain, diff)
	}
	// Require the feature alone to hold the host
	if diff := cmp.Diff([]string{feature}, c.Hosts[0].NeededBy.Run); diff != "" {
		t.Errorf("Remove(%s) by (-want +got):\n%s", fixture.Subdomain, diff)
	}
}

// Removing a host o3s itself needs drops it, since the user decides over o3s's own hosts.
func TestRemoveDropsAHostO3sItselfNeeds(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{"o3s"}}})

	kept, err := c.Remove(fixture.Host)

	// Stop when the removal is turned away
	if err != nil {
		t.Fatalf("Remove(%s) = %v", fixture.Host, err)
	}
	// Require the host gone
	if len(c.Hosts) != 0 || kept != nil {
		t.Errorf("Remove(%s) = kept %v, hosts %v, want the host gone", fixture.Host, kept, c.Hosts)
	}
}

// Removing a host o3s and a feature need keeps it for the feature alone, and names the feature.
func TestRemoveKeepsAHostO3sSharesWithAFeature(t *testing.T) {
	feature := fixture.Store + "/" + fixture.Feature
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{feature, "o3s"}}})

	kept, err := c.Remove(fixture.Host)

	// Stop when the removal is turned away
	if err != nil {
		t.Fatalf("Remove(%s) = %v", fixture.Host, err)
	}
	// Require the feature named as the one still in need
	if diff := cmp.Diff([]string{feature}, kept); diff != "" {
		t.Errorf("Remove(%s) kept (-want +got):\n%s", fixture.Host, diff)
	}
	// Require the feature alone to hold the host
	if diff := cmp.Diff([]string{feature}, c.Hosts[0].NeededBy.Build); diff != "" {
		t.Errorf("Remove(%s) build (-want +got):\n%s", fixture.Host, diff)
	}
}

// Removing a host that features alone brought is turned away, since the features own it.
func TestRemoveTurnsAwayAHostOnlyFeaturesBrought(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.OtherHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{fixture.Store + "/" + fixture.Feature}}})

	_, err := c.Remove(fixture.OtherHost)

	// Require the refusal to point at the features
	if !errors.Is(err, config.ErrOwnedByFeatures) {
		t.Errorf("Remove(%s) = %v, want ErrOwnedByFeatures", fixture.OtherHost, err)
	}
}

// Removing a host the allowlist lacks is turned away.
func TestRemoveTurnsAwayAnUnknownHost(t *testing.T) {
	var c config.Config

	_, err := c.Remove(fixture.Host)

	// Require the refusal to name the unknown host
	if !errors.Is(err, config.ErrUnknownHost) {
		t.Errorf("Remove(%s) = %v, want ErrUnknownHost", fixture.Host, err)
	}
}

// A change can open a host for good again and take its secrets off, the end time and every binding gone.
func TestAllowOpensForGoodAndTakesTheSecretOff(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Subdomain, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header"}}}, NeededBy: config.NeededBy{Run: []string{"user"}}, Expires: fixture.LongAgoText})

	diffs, err := c.Allow(config.Change{Name: fixture.Subdomain, ForGood: true, NoSecret: true})

	// Stop when the update is turned away
	if err != nil {
		t.Fatalf("Allow(%s) = %v", fixture.Subdomain, err)
	}
	want := []config.Host{{Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}}}
	// Require the host open for good and free of a secret
	if diff := cmp.Diff(want, c.Hosts); diff != "" {
		t.Errorf("Allow(%s) hosts (-want +got):\n%s", fixture.Subdomain, diff)
	}
	wantDiffs := []config.Diff{{Field: "secrets", Old: fixture.Secret}, {Field: "expires", Old: fixture.LongAgoText}}
	// Report every field taken off
	if diff := cmp.Diff(wantDiffs, diffs); diff != "" {
		t.Errorf("Allow(%s) diffs (-want +got):\n%s", fixture.Subdomain, diff)
	}
}

// The allowlist lets a host through on a port it names, by its name or by a wildcard above it.
func TestAllowsReadsNamesAndWildcards(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.OtherPort}, NeededBy: config.NeededBy{Run: []string{"user"}}}, config.Host{Name: fixture.OtherWildcard, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}})
	tests := []struct {
		host string
		port int
		want bool
	}{
		{fixture.Host, fixture.OtherPort, true},
		{fixture.Host, fixture.Port, false},
		{"api." + fixture.OtherHost, fixture.Port, true},
		{fixture.ThirdHost, fixture.Port, false},
	}
	// Check every host and port
	for _, tt := range tests {
		// Report a host read otherwise
		if got := c.Allows(config.Run, tt.host, tt.port); got != tt.want {
			t.Errorf("Allows(%s, %d) = %v, want %v", tt.host, tt.port, got, tt.want)
		}
	}
}

// A name counts as listed on any port, by its own entry or by a wildcard above it, and a wildcard leaves its apex out.
func TestNameRuleReadsNamesAndWildcardsOnAnyPort(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.OtherPort}, NeededBy: config.NeededBy{Run: []string{"user"}}}, config.Host{Name: fixture.OtherWildcard, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}})
	tests := []struct {
		name string
		want string
	}{
		{fixture.Host, fixture.Host},
		{"api." + fixture.OtherHost, fixture.OtherWildcard},
		{fixture.OtherHost, ""},
		{fixture.ThirdHost, ""},
	}
	// Check every name
	for _, tt := range tests {
		got, ok := c.NameRule(config.Run, tt.name)

		// Report a name read otherwise
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("NameRule(%s) = %q, %v, want %q", tt.name, got, ok, tt.want)
		}
	}
}

// A host lets datagrams through only where its entry opens UDP, on the ports it lists, while streams pass either way.
func TestRuleLetsDatagramsThroughWhereTheEntryOpensUDP(t *testing.T) {
	run := config.NeededBy{Run: []string{"user"}}
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, UDP: true, NeededBy: run}, config.Host{Name: fixture.OtherHost, Ports: []int{fixture.Port}, NeededBy: run})
	tests := []struct {
		network, host string
		port          int
		want          string
	}{
		{"udp", fixture.Host, fixture.Port, fixture.Host},
		{"tcp", fixture.Host, fixture.Port, fixture.Host},
		{"udp", fixture.Host, fixture.OtherPort, ""},
		{"udp", fixture.OtherHost, fixture.Port, ""},
		{"tcp", fixture.OtherHost, fixture.Port, fixture.OtherHost},
	}
	// Check every network, host and port
	for _, tt := range tests {
		got, ok := c.Rule(config.Run, tt.network, tt.host, tt.port)

		// Report an entry other than the one that opens the network
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("Rule(%s, %s, %d) = %q, %v, want %q", tt.network, tt.host, tt.port, got, ok, tt.want)
		}
	}
}

// The entry that lets a host through is the one a test names, its own name or the wildcard above it.
func TestRuleNamesTheEntryThatLetsAHostThrough(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Host, Ports: []int{fixture.OtherPort}, NeededBy: config.NeededBy{Run: []string{"user"}}}, config.Host{Name: fixture.OtherWildcard, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}})
	tests := []struct {
		host string
		port int
		want string
	}{
		{fixture.Host, fixture.OtherPort, fixture.Host},
		{"api." + fixture.OtherHost, fixture.Port, fixture.OtherWildcard},
		{fixture.Host, fixture.Port, ""},
	}
	// Check every host and port
	for _, tt := range tests {
		got, ok := c.Rule(config.Run, "tcp", tt.host, tt.port)

		// Report an entry other than the one that covers the host
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("Rule(%s, %d) = %q, %v, want %q", tt.host, tt.port, got, ok, tt.want)
		}
	}
}

// An address is let through by the narrowest address or range that holds it and opens the port, an IPv4-mapped address
// read as the IPv4 address it wraps, and a name entry covers names alone.
func TestRuleNamesTheNarrowestRangeThatHoldsAnAddress(t *testing.T) {
	c := aConfigThatAllows(
		config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
		config.Host{Name: fixture.Address, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
		config.Host{Name: fixture.Range, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
		config.Host{Name: fixture.InnerRange, Ports: []int{fixture.OtherPort}, NeededBy: config.NeededBy{Run: []string{"user"}}},
	)
	tests := map[string]struct {
		host string
		port int
		want string
	}{
		"IPv4-mapped address": {"::ffff:" + fixture.RangeAddress, fixture.OtherPort, fixture.InnerRange},
		"IPv6 address":        {fixture.AddressV6, fixture.Port, ""},
		"address by a wider range on its own port": {fixture.RangeAddress, fixture.Port, fixture.Range},
		"address by its own entry":                 {fixture.Address, fixture.Port, fixture.Address},
		"address by the narrowest range":           {fixture.RangeAddress, fixture.OtherPort, fixture.InnerRange},
		"address on a port no entry opens":         {fixture.Address, fixture.OtherPort, ""},
		"address outside every range":              {fixture.Gateway, fixture.Port, ""},
		"name by its own entry":                    {fixture.Host, fixture.Port, fixture.Host},
	}
	// Check every host and port
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, ok := c.Rule(config.Run, "tcp", tt.host, tt.port)

			// Report an entry other than the narrowest that holds the host
			if got != tt.want || ok != (tt.want != "") {
				t.Errorf("Rule(%s, %d) = %q, %v, want %q", tt.host, tt.port, got, ok, tt.want)
			}
		})
	}
}

// A range joins by its first address, so a range written past it, or a range of one, lands where its own spelling would.
func TestAllowWritesARangeByItsFirstAddress(t *testing.T) {
	tests := map[string]struct {
		name string
		want string
	}{
		"range by its first address":   {fixture.Range, fixture.Range},
		"range of one":                 {fixture.Address + "/32", fixture.Address},
		"range past its first address": {fixture.RangeAddress + "/24", fixture.Range},
	}
	// Allow every spelling in a config of its own
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var c config.Config

			_, err := c.Allow(config.Change{Name: tt.name})

			// Stop when the change is turned away
			if err != nil {
				t.Fatalf("Allow(%s) = %v", tt.name, err)
			}
			// Require the host under the range's own spelling
			if _, ok := c.Find(tt.want); !ok || len(c.Hosts) != 1 {
				t.Errorf("Allow(%s) hosts = %+v, want one named %s", tt.name, c.Hosts, tt.want)
			}
		})
	}
}

// Removing a range by another spelling of it takes off the entry the range joined as.
func TestRemoveFindsARangeByAnySpelling(t *testing.T) {
	c := aConfigThatAllows(config.Host{Name: fixture.Range, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	_, err := c.Remove(fixture.RangeAddress + "/24")

	// Require the range gone
	if err != nil || len(c.Hosts) != 0 {
		t.Errorf("Remove(%s/24) = %v with hosts %+v, want nil and none", fixture.RangeAddress, err, c.Hosts)
	}
}

// A name is let through by its own entry above every wildcard, and by the nearest wildcard above a farther one,
// whichever order the allowlist holds them in.
func TestRuleNamesTheClosestNameEntry(t *testing.T) {
	deep := "*.api." + fixture.OtherHost
	c := aConfigThatAllows(
		config.Host{Name: fixture.OtherWildcard, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
		config.Host{Name: deep, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
		config.Host{Name: "www." + fixture.OtherHost, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
	)
	tests := map[string]struct {
		host string
		want string
	}{
		"name by its own entry":        {"www." + fixture.OtherHost, "www." + fixture.OtherHost},
		"name by the nearest wildcard": {"eu.api." + fixture.OtherHost, deep},
		"name by the farther wildcard": {"cdn." + fixture.OtherHost, fixture.OtherWildcard},
	}
	// Check every host
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, ok := c.Rule(config.Run, "tcp", tt.host, fixture.Port)

			// Report an entry other than the closest that covers the host
			if got != tt.want || !ok {
				t.Errorf("Rule(%s) = %q, %v, want %q", tt.host, got, ok, tt.want)
			}
		})
	}
}

// An address or range that reaches a range no rule opens is turned away, naming the range it reaches.
func TestAllowNamesTheBlockedRangeAnEntryReaches(t *testing.T) {
	tests := map[string]struct {
		name, blocked string
	}{
		"benchmarking range": {fixture.WiderThanStandIn, fixture.StandInRange},
		"every address":      {fixture.EveryAddress, fixture.ThisNetwork},
		"loopback address":   {fixture.LoopbackAddress, fixture.LoopbackRange},
		"metadata server":    {fixture.MetadataAddress, fixture.LinkLocalRange},
	}
	// Allow every entry in a config of its own
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var c config.Config

			_, err := c.Allow(config.Change{Name: tt.name})

			var got *config.ClosedError
			want := &config.ClosedError{Host: tt.name, Range: netip.MustParsePrefix(tt.blocked)}
			// Require the rejection to name the entry and the blocked range
			if !errors.Is(err, config.ErrInvalid) || !errors.As(err, &got) || *got != *want {
				t.Errorf("Allow(%s) = %v, want ErrInvalid as %+v", tt.name, err, want)
			}
		})
	}
}

// Removing an entry no rule opens drops it whole, whoever needs it, as it lets nothing through.
func TestRemoveDropsAClosedEntryFeaturesBrought(t *testing.T) {
	c := aConfigThatAllows(
		config.Host{Name: fixture.LoopbackAddress, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{fixture.Store + "/" + fixture.Feature}}},
		config.Host{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
	)

	kept, err := c.Remove(fixture.LoopbackAddress)

	want := []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}}}
	// Require the entry gone and every other one kept
	if err != nil || kept != nil || !cmp.Equal(want, c.Hosts) {
		t.Errorf("Remove(%s) = %v, %v with hosts %v, want nil, nil with %v", fixture.LoopbackAddress, kept, err, c.Hosts, want)
	}
}

// Removing a host the user bound a secret on for the build, while a feature still needs the host in the build, keeps
// the host for the feature and takes the user's secret out of the build.
func TestRemoveTakesTheUsersBuildSecretOffAHostAFeatureKeeps(t *testing.T) {
	feature := fixture.Store + "/" + fixture.Feature
	c := aConfigThatAllows(config.Host{
		Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Build: []string{feature, "user"}},
		Secrets: []config.Binding{{Name: fixture.Secret, NeededBy: &config.NeededBy{Build: []string{"user"}}}},
	})

	_, err := c.Remove(fixture.Subdomain)

	// Require the host kept for the feature, with no secret left for the build
	if err != nil || len(c.Hosts) != 1 || len(c.BoundSecrets(config.Build)) != 0 {
		t.Errorf("Remove(%s) = %v, hosts %+v, build secrets %v, want the host kept and no build secret", fixture.Subdomain, err, c.Hosts, c.BoundSecrets(config.Build))
	}
}

// Removing a host whose secret the user binds for the run by default, while a feature still needs the host, keeps the
// host for the feature and takes the user's secret out of the run.
func TestRemoveTakesTheUsersRunSecretOffAHostAFeatureKeeps(t *testing.T) {
	feature := fixture.Store + "/" + fixture.Feature
	c := aConfigThatAllows(config.Host{
		Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{feature, "user"}},
		Secrets: []config.Binding{{Name: fixture.Secret}},
	})

	_, err := c.Remove(fixture.Subdomain)

	// Require the host kept for the feature, with no secret left for the run
	if err != nil || len(c.Hosts) != 1 || len(c.BoundSecrets(config.Run)) != 0 {
		t.Errorf("Remove(%s) = %v, hosts %+v, run secrets %v, want the host kept and no run secret", fixture.Subdomain, err, c.Hosts, c.BoundSecrets(config.Run))
	}
}
