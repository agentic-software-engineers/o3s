package config

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/fakeip"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

var (
	// domainName matches a lowercase domain, optionally led by a wildcard label, whose last label holds a letter.
	domainName = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)*([a-z0-9][a-z0-9-]*)?[a-z]([a-z0-9-]*[a-z0-9])?$`)
	// envName matches an uppercase environment variable name.
	envName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	// alwaysBlocked are the addresses no rule opens: a machine's own services, link-local, the cloud metadata servers
	// and the range of addresses that stand in for names.
	alwaysBlocked = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("169.254.0.0/16"),
		fakeip.Range,
		netip.MustParsePrefix("::/128"),
		netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("fd20:ce::254/128"),
		netip.MustParsePrefix("fd00:ec2::254/128"),
		netip.MustParsePrefix("fd00:ec2::23/128"),
	}
	// inward are the private and special-use networks: private and shared networks, multicast, the reserved ranges
	// and the local-use NAT64 range of RFC 8215. An address or range inside one of them opens it, while a wider range
	// and a name that resolves into one leave it closed. The documentation ranges stay open, as they stay off the
	// internet's routes.
	inward = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("224.0.0.0/4"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("fc00::/7"),
		netip.MustParsePrefix("ff00::/8"),
		netip.MustParsePrefix("64:ff9b:1::/48"),
	}
	// nat64 is the well-known prefix of RFC 6052, whose addresses a NAT64 translator carries to the IPv4 address in
	// their last 32 bits.
	nat64 = netip.MustParsePrefix("64:ff9b::/96")
)

// ClosedError reports a host whose addresses reach a range no rule opens, with the first such range.
type ClosedError struct {
	Host  string
	Range netip.Prefix
}

// Error names the host and the range it reaches.
func (e *ClosedError) Error() string {
	return fmt.Sprintf("%s host %q, which reaches %s, a range o3s keeps closed under every rule", ErrInvalid, e.Host, e.Range)
}

// Unwrap marks the host as one the allowlist turns away.
func (e *ClosedError) Unwrap() error {
	return ErrInvalid
}

// validate holds a change to the allowlist's rules, naming the first rule it breaks.
func validate(ch Change) error {
	// Require the fields in the forms the allowlist takes
	if err := validateFields(ch); err != nil {
		return err
	}
	return checkOpen(ch.Name)
}

// checkOpen requires an address or range to stay clear of the ranges no rule opens, naming the first it reaches.
func checkOpen(name string) error {
	// Name the first range no rule opens that the host reaches
	if blocked, ok := reaches(name); ok {
		return &ClosedError{Host: name, Range: blocked}
	}
	return nil
}

// validateFields holds a change's fields to the forms the allowlist takes, naming the first rule it breaks.
func validateFields(ch Change) error {
	// Require a host in one of the forms the allowlist matches
	if !validName(ch.Name) {
		return fmt.Errorf("%w host %q, want example.com, *.example.com, an IPv4 address or an IPv4 CIDR", ErrInvalid, ch.Name)
	}
	// Require every port inside the TCP range
	for _, p := range ch.Ports {
		// Name the first port outside the range
		if p < 1 || p > 65535 {
			return fmt.Errorf("%w port %d, want 1-65535", ErrInvalid, p)
		}
	}
	names := map[string]bool{}
	// Require every binding in the forms the allowlist takes
	for _, b := range ch.Secrets {
		// Name the first binding that breaks a rule
		if err := validateBinding(ch.Name, b); err != nil {
			return err
		}
		// Keep each secret to one binding, so a change names the binding it means
		if names[b.Name] {
			return fmt.Errorf("%w secret %s bound twice on %s", ErrInvalid, b.Name, ch.Name)
		}
		names[b.Name] = true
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
// as every name below the domain it leads, and a range as every address in it outside the networks it leaves closed.
func Reading(name string) string {
	// Read a range as every address in it, outside the networks it leaves closed
	if r, ok := Range(name); ok && !r.IsSingleIP() {
		reading := "every address in " + r.String()
		closed := ClosedUnder(name)
		// Name the networks the range leaves closed
		if len(closed) > 0 {
			reading += " outside " + words.JoinAnd(closed)
		}
		return reading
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

// AlwaysBlocked reports whether an address reaches a range no rule opens.
func AlwaysBlocked(ip netip.Addr) bool {
	ip = reached(ip)
	return slices.ContainsFunc(alwaysBlocked, func(r netip.Prefix) bool { return r.Contains(ip) })
}

// Inward reports whether an address reaches a private or special-use network.
func Inward(ip netip.Addr) bool {
	ip = reached(ip)
	return slices.ContainsFunc(inward, func(r netip.Prefix) bool { return r.Contains(ip) })
}

// Opens reports whether the entry that let an address through opens it: an address that reaches outside the private
// and special-use networks, or one that reaches inside such a network the entry lies within, as the user named that
// network.
func Opens(ip netip.Addr, entry string) bool {
	named, _ := Range(entry)
	ip = reached(ip)
	return !slices.ContainsFunc(inward, func(r netip.Prefix) bool { return r.Contains(ip) && !within(named, r) })
}

// reached is the address a connection to the address lands on: the IPv4 address a NAT64 address of the well-known
// prefix carries, and the address itself otherwise.
func reached(ip netip.Addr) netip.Addr {
	// Take an address outside the well-known prefix as it stands
	if !nat64.Contains(ip) {
		return ip
	}
	b := ip.As16()
	return netip.AddrFrom4([4]byte(b[12:]))
}

// ClosedUnder names the private and special-use networks a host's range reaches past, which stay closed under it
// until an entry inside one of them opens it.
func ClosedUnder(name string) []string {
	named, ok := Range(name)
	var closed []string
	// Take each network the range overlaps without lying inside it
	for _, r := range inward {
		// Take a network the range reaches past
		if ok && r.Overlaps(named) && !within(named, r) {
			closed = append(closed, r.String())
		}
	}
	return closed
}

// within reports whether a range lies inside another.
func within(inner, outer netip.Prefix) bool {
	return inner.Bits() >= outer.Bits() && outer.Contains(inner.Addr())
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
	// Keep pins to a host with a secret, whose tunnels the proxy opens and checks the key of
	if len(h.Pins) > 0 && len(h.Secrets) == 0 {
		return fmt.Errorf("%w pins on %s, which binds no secret, want a secret beside them", ErrInvalid, h.Name)
	}
	// Require every pin in the one form the proxy reads
	for _, pin := range h.Pins {
		// Name the first pin in another form
		if _, err := ParsePin(pin); err != nil {
			return fmt.Errorf("%w pin %q on %s, want sha256/ and the base64 SHA-256 of the key", ErrInvalid, pin, h.Name)
		}
	}
	certs := 0
	// Hold every binding to the rules that span the host
	for _, b := range h.Secrets {
		// Count the bindings that show a client certificate
		if slices.Contains(b.Inject, Cert) {
			certs++
		}
		// Keep a binding to the ports its host opens
		for _, port := range b.Ports {
			// Turn away a port the host leaves closed
			if !slices.Contains(h.Ports, port) {
				return fmt.Errorf("%w secret %s on %s takes port %d, which its host leaves closed", ErrInvalid, b.Name, h.Name, port)
			}
		}
		// Keep a binding inside the time its host stays open
		if outlives(b.Expires, h.Expires) {
			return fmt.Errorf("%w secret %s on %s ends at %s, after its host closes at %s", ErrInvalid, b.Name, h.Name, b.Expires, h.Expires)
		}
	}
	// Show one client certificate per host, as one handshake carries one
	if certs > 1 {
		return fmt.Errorf("%w inject cert on more than one secret of %s, want one client certificate", ErrInvalid, h.Name)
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
