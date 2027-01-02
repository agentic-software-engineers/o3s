package config

import (
	"cmp"
	"net/netip"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// order sorts hosts by apex, jobs and keys by name and stores by id, so a diff shows each change alone.
func (c *Config) order() {
	slices.SortStableFunc(c.Jobs, func(a, b Job) int { return strings.Compare(a.Name, b.Name) })
	slices.SortStableFunc(c.Keys, func(a, b Key) int { return strings.Compare(a.Name, b.Name) })
	slices.SortStableFunc(c.Hosts, func(a, b Host) int { return compareHosts(a.Name, b.Name) })
	slices.SortStableFunc(c.Stores, func(a, b Store) int { return strings.Compare(a.ID, b.ID) })
	slices.SortStableFunc(c.OAuth, func(a, b OAuth) int { return strings.Compare(a.Name, b.Name) })
	slices.SortStableFunc(c.Rights, func(a, b Rights) int { return strings.Compare(a.Name, b.Name) })
}

// hostKey places a host in the apex order, with domains before addresses.
type hostKey struct {
	address bool
	apex    string
	sub     bool
	name    string
	prefix  netip.Prefix
}

// keyOf places a host in the apex order.
func keyOf(name string) hostKey {
	// Place an address or a range by its first address and its width
	if prefix, ok := Range(name); ok {
		return hostKey{address: true, prefix: prefix}
	}
	bare := strings.TrimPrefix(name, "*.")
	apex, err := publicsuffix.EffectiveTLDPlusOne(bare)
	// Treat a name that lacks a registrable domain as its own apex
	if err != nil {
		apex = bare
	}
	return hostKey{apex: apex, sub: name != apex, name: bare}
}

// compareHosts orders two hosts by apex, the apex before its subdomains, and addresses last.
func compareHosts(a, b string) int {
	ka, kb := keyOf(a), keyOf(b)
	// Put addresses after every domain
	if ka.address != kb.address {
		return boolOrder(ka.address, kb.address)
	}
	// Order addresses by their start, then by their width
	if ka.address {
		return cmp.Or(ka.prefix.Addr().Compare(kb.prefix.Addr()), cmp.Compare(ka.prefix.Bits(), kb.prefix.Bits()))
	}
	return cmp.Or(strings.Compare(ka.apex, kb.apex), boolOrder(ka.sub, kb.sub), strings.Compare(ka.name, kb.name))
}

// boolOrder puts false before true.
func boolOrder(a, b bool) int {
	// Keep equal flags in place
	if a == b {
		return 0
	}
	// Put the false one first
	if !a {
		return -1
	}
	return 1
}
