package config_test

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A change outside the allowlist's rules leaves the config as it was and names the rule it broke.
func TestAllowRejectsAChangeOutsideTheRules(t *testing.T) {
	tests := []struct {
		name   string
		change config.Change
	}{
		{name: "uppercase host", change: config.Change{Name: "Example.com"}},
		{name: "host with a scheme", change: config.Change{Name: "https://" + fixture.Host}},
		{name: "wildcard inside a label", change: config.Change{Name: "api.*.example.com"}},
		{name: "IPv6 address", change: config.Change{Name: "::1"}},
		{name: "CIDR beyond 32 bits", change: config.Change{Name: "192.0.2.0/33"}},
		{name: "octet past 255", change: config.Change{Name: "256.0.0.1"}},
		{name: "address short of four octets", change: config.Change{Name: "192.0.2"}},
		{name: "top-level label of digits alone", change: config.Change{Name: "example.123"}},
		{name: "port zero", change: config.Change{Name: fixture.Host, Ports: []int{0}}},
		{name: "port past the range", change: config.Change{Name: fixture.Host, Ports: []int{65536}}},
		{name: "lowercase secret", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: "example_token"}}}},
		{name: "unknown inject site", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"cookie"}}}}},
		{name: "inject without a secret", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Inject: []string{"header"}}}}},
		{name: "header name with a space", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"header:Api Key"}}}}},
		{name: "method with a space", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Methods: []string{"GET POST"}}}}},
		{name: "path outside the root", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Paths: []string{"v4/**"}}}}},
		{name: "path with a query", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Paths: []string{fixture.InsidePath + "?page=1"}}}}},
		{name: "double star within a segment", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Paths: []string{fixture.BrokenGlob}}}}},
		{name: "unknown helper", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Helper: []string{fixture.UnknownHelper}}}}},
		{name: "username with a space", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Username: "user name"}}}},
		{name: "binding end in another shape", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Expires: "tomorrow"}}}},
		{name: "binding past its host", change: config.Change{Name: fixture.Subdomain, Expires: fixture.InAnHourText, Secrets: []config.Binding{{Name: fixture.Secret, Expires: fixture.InTwoHoursText}}}},
		{name: "two client certificates", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"cert"}}, {Name: fixture.OtherSecret, Inject: []string{"cert"}}}}},
		{name: "cert beside a site", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"cert", "header"}}}}},
		{name: "token endpoint outside the root", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Path: "token", Spec: config.RegistrySpec}}}}},
		{name: "token endpoint with a query", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Path: fixture.TokenPath + "?service=1", Spec: config.RegistrySpec}}}}},
		{name: "token endpoint as a glob", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Path: fixture.PathGlob, Spec: config.RegistrySpec}}}}},
		{name: "token endpoint without a path", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Spec: config.RegistrySpec}}}}},
		{name: "token endpoint of the oauth spec", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Path: fixture.TokenPath, Spec: "oauth"}}}}},
		{name: "token endpoint of an unknown spec", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Exchange: config.Exchange{Path: fixture.TokenPath, Spec: "saml"}}}}},
		{name: "token endpoint of a client certificate", change: config.Change{Name: fixture.Subdomain, Secrets: []config.Binding{{Name: fixture.Secret, Inject: []string{"cert"}, Exchange: config.Exchange{Path: fixture.TokenPath, Spec: config.RegistrySpec}}}}},
	}
	// Check every change against the same empty config
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var c config.Config

			_, err := c.Allow(tt.change)

			// Require the rejection to name the broken rule
			if !errors.Is(err, config.ErrInvalid) {
				t.Errorf("Allow(%+v) = %v, want ErrInvalid", tt.change, err)
			}
			// Require the config to stay as it was
			if diff := cmp.Diff(config.Config{}, c); diff != "" {
				t.Errorf("Allow(%+v) changed the config (-want +got):\n%s", tt.change, diff)
			}
		})
	}
}

// A change inside the allowlist's rules goes through, whatever form of host it names.
func TestAllowAcceptsEveryFormOfHost(t *testing.T) {
	names := []string{fixture.Host, fixture.OtherWildcard, fixture.Address, fixture.Range, "example1.com", "1example.com", "xn--bcher-kva.example", "localhost"}
	// Check every form against its own empty config
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			var c config.Config

			_, err := c.Allow(config.Change{Name: name})

			// Report a form the rules turned away
			if err != nil {
				t.Errorf("Allow(%q) = %v, want it allowed", name, err)
			}
		})
	}
}

// A host reads as what it covers: a name or an address as it stands, a wildcard as every name below its domain, and a
// range as every address in it outside the private networks it reaches past.
func TestReadingNamesWhatAHostCovers(t *testing.T) {
	tests := map[string]string{
		fixture.Host:             fixture.Host,
		fixture.OtherWildcard:    "every name below " + fixture.OtherHost,
		fixture.Address:          fixture.Address,
		fixture.Range:            "every address in " + fixture.Range,
		fixture.PrivateRange:     "every address in " + fixture.PrivateRange,
		fixture.WiderThanPrivate: "every address in " + fixture.WiderThanPrivate + " outside " + fixture.PrivateNetwork,
	}
	// Read every form
	for name, want := range tests {
		// Report a host that reads otherwise
		if got := config.Reading(name); got != want {
			t.Errorf("Reading(%q) = %q, want %q", name, got, want)
		}
	}
}

// A range names the private networks it reaches past, which stay closed under it, and leaves out the one it lies in.
func TestClosedUnderNamesThePrivateNetworksARangeReachesPast(t *testing.T) {
	tests := map[string][]string{
		fixture.Host:             nil,
		fixture.Range:            nil,
		fixture.PrivateAddress:   nil,
		fixture.PrivateRange:     nil,
		fixture.PrivateNetwork:   nil,
		fixture.WiderThanPrivate: {fixture.PrivateNetwork},
	}
	// Read every entry
	for name, want := range tests {
		// Report an entry that names other networks
		if diff := cmp.Diff(want, config.ClosedUnder(name)); diff != "" {
			t.Errorf("ClosedUnder(%q) (-want +got):\n%s", name, diff)
		}
	}
}
