package proxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"

	"github.com/agentic-software-engineers/o3s/internal/config"
)

// Resolver finds the addresses a name leads to.
type Resolver interface {
	// LookupNetIP answers with the addresses of the host.
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// errInward reports a host whose address leads into a network or to a machine's own services.
var errInward = errors.New("address leads inward")

// inward are the addresses a listed name is refused at, on top of the ones no rule opens: private and shared networks
// and the special-use ranges. An address entry opens the ones inside the network it lies in. The documentation ranges
// stay open, as they stay off the internet's routes.
var inward = prefixes(
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"100.64.0.0/10",
	"192.0.0.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
	"fc00::/7",
	"ff00::/8",
)

// prefixes reads the ranges.
func prefixes(ranges ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ranges))
	// Read each range
	for i, r := range ranges {
		out[i] = netip.MustParsePrefix(r)
	}
	return out
}

// within reports whether the address lies in one of the ranges.
func within(ip netip.Addr, ranges []netip.Prefix) bool {
	// Look at each range
	for _, r := range ranges {
		// Report the first range that holds the address
		if r.Contains(ip) {
			return true
		}
	}
	return false
}

// opens reports whether the entry that let an address through opens it: an address outside the inward ranges, or one
// inside an inward range the entry lies within, as the user named that network.
func opens(ip netip.Addr, rule string) bool {
	named, _ := config.Range(rule)
	// Look at each inward range
	for _, r := range inward {
		// Keep an inward address shut to an entry that reaches past the range
		if r.Contains(ip) && (named.Bits() < r.Bits() || !r.Contains(named.Addr())) {
			return false
		}
	}
	return true
}

// outward hands back the addresses the proxy may dial for a host the entry let through: an address as the IPv4 address
// it wraps where it lies outside the ranges no rule opens and the entry opens it, and a name's outward addresses in the
// order the resolver gave.
func (p *Proxy) outward(ctx context.Context, host, rule string) ([]netip.Addr, error) {
	// Take an address the allowlist names, once it lies outside the ranges no rule opens and the entry opens it
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		// Refuse an address no rule opens, or an inward one the entry leaves shut
		if config.AlwaysBlocked(ip) || !opens(ip, rule) {
			return nil, fmt.Errorf("%w: %s", errInward, ip)
		}
		return []netip.Addr{ip}, nil
	}
	ips, err := p.resolver.LookupNetIP(ctx, "ip", host)
	// Hand back a name that fails to resolve
	if err != nil {
		return nil, err
	}
	var out []netip.Addr
	// Keep each outward address in the order the resolver gave
	for _, ip := range ips {
		ip = ip.Unmap()
		// Keep an address that leads outward
		if !config.AlwaysBlocked(ip) && !within(ip, inward) {
			out = append(out, ip)
		}
	}
	// Report a name whose every address leads inward
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: %s resolves to %v", errInward, host, ips)
	}
	return out, nil
}

// open dials the first outward address that answers for a host the entry let through, dialing the very address it
// checked, and hands back the connection with the address it reached.
func (p *Proxy) open(ctx context.Context, network, host, port, rule string) (net.Conn, netip.Addr, error) {
	addrs, err := p.outward(ctx, host, rule)
	// Hand back a host whose addresses lead inward or stay unknown
	if err != nil {
		return nil, netip.Addr{}, err
	}
	var last error
	// Try each outward address in turn
	for _, ip := range addrs {
		c, err := p.raw(ctx, network, net.JoinHostPort(ip.String(), port))
		// Hand back the first connection that opens
		if err == nil {
			return c, ip, nil
		}
		last = err
	}
	return nil, netip.Addr{}, last
}

// reach dials a host the policy let through on the first of its outward addresses that answers, by the entry that
// lets it through.
func (p *Proxy) reach(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	// Hand back an address that lacks its port
	if err != nil {
		return nil, err
	}
	n, _ := strconv.Atoi(port)
	rule, _ := p.rule(host, n)
	c, _, err := p.open(ctx, network, host, port, rule)
	return c, err
}
