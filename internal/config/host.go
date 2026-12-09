package config

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

var (
	// domainName matches a lowercase domain, optionally led by a wildcard label, whose last label holds a letter.
	domainName = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)*([a-z0-9][a-z0-9-]*)?[a-z]([a-z0-9-]*[a-z0-9])?$`)
	// envName matches an uppercase environment variable name.
	envName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	// injectSites lists where the proxy may place a secret in a request.
	injectSites = []string{"header", "query", "body"}
	// alwaysBlocked are the addresses no rule opens: a machine's own services, link-local, the cloud metadata servers
	// and the benchmarking range o3s reserves for addresses that stand in for names.
	alwaysBlocked = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("::/128"),
		netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("fd20:ce::254/128"),
		netip.MustParsePrefix("fd00:ec2::254/128"),
		netip.MustParsePrefix("fd00:ec2::23/128"),
	}
)

// validate holds a change to the allowlist's rules, naming the first rule it breaks.
func validate(ch Change) error {
	// Require a host in one of the forms the allowlist matches
	if !validName(ch.Name) {
		return fmt.Errorf("%w host %q, want example.com, *.example.com, an IPv4 address or an IPv4 CIDR", ErrInvalid, ch.Name)
	}
	// Require an address or range to stay clear of the ranges no rule opens
	if blocked, ok := reaches(ch.Name); ok {
		return fmt.Errorf("%w host %q, which reaches %s, a range o3s keeps closed under every rule", ErrInvalid, ch.Name, blocked)
	}
	// Require every port inside the TCP range
	for _, p := range ch.Ports {
		// Name the first port outside the range
		if p < 1 || p > 65535 {
			return fmt.Errorf("%w port %d, want 1-65535", ErrInvalid, p)
		}
	}
	// Require a secret to read as an environment variable
	if ch.Secret != "" && !envName.MatchString(ch.Secret) {
		return fmt.Errorf("%w secret %q, want an uppercase env name", ErrInvalid, ch.Secret)
	}
	// Require every inject site to be one the proxy knows
	for _, site := range ch.Inject {
		// Name the first site the proxy lacks
		if !slices.Contains(injectSites, site) {
			return fmt.Errorf("%w inject %q, want header, query or body", ErrInvalid, site)
		}
	}
	// Require an end time in the one shape the host process reads
	if ch.Expires != "" && !validEndTime(ch.Expires) {
		return fmt.Errorf("%w expires %q, want UTC with whole seconds like %s", ErrInvalid, ch.Expires, EndTimeLayout)
	}
	return nil
}

// CheckHost holds a host's name to the forms the allowlist matches, naming the rule it breaks.
func CheckHost(name string) error {
	return validate(Change{Name: name})
}

// Reading writes what a host's name covers, the way a sentence names it: a name or an address as it stands, a wildcard
// as every name below the domain it leads, and a range as every address in it.
func Reading(name string) string {
	// Read a range as every address in it
	if r, ok := Range(name); ok && !r.IsSingleIP() {
		return "every address in " + r.String()
	}
	// Read a wildcard as every name below its domain
	if domain, ok := strings.CutPrefix(name, "*."); ok {
		return "every name below " + domain
	}
	return spelling(name)
}

// Range reads a host's name as the addresses it covers, a range from its first address and a single address as a
// range of one, and reports whether the name covers addresses at all.
func Range(name string) (netip.Prefix, bool) {
	// Read a range from its first address
	if prefix, err := netip.ParsePrefix(name); err == nil {
		return prefix.Masked(), true
	}
	// Read a single address as a range of one
	if addr, err := netip.ParseAddr(name); err == nil {
		return netip.PrefixFrom(addr, addr.BitLen()), true
	}
	return netip.Prefix{}, false
}

// AlwaysBlocked reports whether an address lies in a range no rule opens.
func AlwaysBlocked(ip netip.Addr) bool {
	return slices.ContainsFunc(alwaysBlocked, func(r netip.Prefix) bool { return r.Contains(ip) })
}

// reaches hands back the first range no rule opens that a host's addresses overlap, and reports whether they overlap
// one.
func reaches(name string) (netip.Prefix, bool) {
	r, ok := Range(name)
	i := slices.IndexFunc(alwaysBlocked, func(b netip.Prefix) bool { return ok && b.Overlaps(r) })
	// Report a host clear of every such range
	if i < 0 {
		return netip.Prefix{}, false
	}
	return alwaysBlocked[i], true
}

// spelling writes a host's name the one way the allowlist keeps it: a range from its first address, a range of one as
// its address, and every other name as it stands.
func spelling(name string) string {
	r, ok := Range(name)
	// Keep a name that covers no addresses as it stands
	if !ok {
		return name
	}
	// Write a range of one as its address
	if r.IsSingleIP() {
		return r.Addr().String()
	}
	return r.String()
}

// validateHost holds a host, as a change leaves it, to the rules that span its fields.
func validateHost(h Host) error {
	// Require a secret wherever inject sites are named
	if len(h.Inject) > 0 && h.Secret == "" {
		return fmt.Errorf("%w inject without a secret on %s", ErrInvalid, h.Name)
	}
	return nil
}

// IsSecretName reports whether a name reads as the environment variable a secret travels in.
func IsSecretName(name string) bool {
	return envName.MatchString(name)
}

// validName reports whether a host is a domain, a wildcard domain, an IPv4 address or an IPv4 CIDR.
func validName(name string) bool {
	// Accept an IPv4 address or range
	if r, ok := Range(name); ok {
		return r.Addr().Is4()
	}
	return !strings.Contains(name, ":") && domainName.MatchString(name)
}
