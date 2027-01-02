package proxy_test

import (
	"bytes"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// connectTo asks the proxy for a tunnel to the host on the listed port and hands back the status.
func connectTo(t *testing.T, p *proxy.Proxy, host string) int {
	t.Helper()
	addr := net.JoinHostPort(host, strconv.Itoa(fixture.Port))
	status, _, _ := rawRequest(t, p, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")
	return status
}

// A listed name that resolves to an address inside a network, or to a machine's own services, is refused before any
// dial, whichever range it lands in.
func TestProxyRefusesANameThatResolvesInward(t *testing.T) {
	inward := map[string]string{
		"private ten":           fixture.PrivateAddress,
		"private 172":           fixture.OtherPrivateAddress,
		"private 192":           fixture.ThirdPrivateAddress,
		"shared carrier":        fixture.SharedAddress,
		"loopback":              fixture.LoopbackAddress,
		"metadata":              fixture.MetadataAddress,
		"unspecified":           fixture.UnspecifiedAddress,
		"protocol assignments":  fixture.ProtocolAddress,
		"benchmarking":          fixture.StandInAddress,
		"broadcast":             fixture.BroadcastAddress,
		"multicast":             fixture.MulticastAddress,
		"loopback v6":           fixture.LoopbackAddressV6,
		"link-local v6":         fixture.LinkLocalAddressV6,
		"unique local v6":       fixture.UniqueLocalAddressV6,
		"mapped loopback":       "::ffff:" + fixture.LoopbackAddress,
		"mapped private":        "::ffff:" + fixture.PrivateAddress,
		"aws metadata v6":       fixture.MetadataAddressV6,
		"gce metadata v6":       fixture.OtherMetadataAddressV6,
		"unspecified v6":        fixture.UnspecifiedAddressV6,
		"multicast v6":          fixture.MulticastAddressV6,
		"mapped metadata":       "::ffff:" + fixture.MetadataAddress,
		"mapped unspecified v4": "::ffff:" + fixture.UnspecifiedAddress,
	}
	// Try each range on its own
	for name, addr := range inward {
		t.Run(name, func(t *testing.T) {
			p, u, _ := proxying(t, listed(fixture.Port))
			u.resolve(addr)

			status := connectTo(t, p, fixture.Host)

			// Require a refusal before any dial
			if status != http.StatusForbidden || len(u.dials()) != 0 {
				t.Errorf("CONNECT %s resolving to %s = %d with dials %v, want %d and none", fixture.Host, addr, status, u.dials(), http.StatusForbidden)
			}
		})
	}
}

// A listed name that resolves inward names the inward verdict in its refusal.
func TestProxyNamesTheInwardVerdictInItsRefusal(t *testing.T) {
	p, u, _ := proxying(t, listed(fixture.Port))
	u.resolve(fixture.PrivateAddress)
	addr := net.JoinHostPort(fixture.Host, strconv.Itoa(fixture.Port))

	status, verdict, _ := refusalOf(t, p, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")

	// Require the refusal with the inward verdict
	if status != http.StatusForbidden || verdict != audit.Inward {
		t.Errorf("CONNECT %s resolving to %s = %d %q, want %d %q", addr, fixture.PrivateAddress, status, verdict, http.StatusForbidden, audit.Inward)
	}
}

// The proxy dials the very address it checked, so the connection lands where the check looked.
func TestProxyDialsTheAddressItChecked(t *testing.T) {
	p, u, _ := proxying(t, listed(fixture.Port))
	u.route(fixture.Port, replying(t, true))

	_ = connectTo(t, p, fixture.Host)

	// Require the dial to name the checked address
	if diff := cmp.Diff([]string{net.JoinHostPort(fixture.Address, strconv.Itoa(fixture.Port))}, u.dials()); diff != "" {
		t.Errorf("dials (-want +got):\n%s", diff)
	}
}

// A name that resolves to inward and outward addresses alike is reached on an outward one alone.
func TestProxySkipsTheInwardAddressesOfAName(t *testing.T) {
	p, u, _ := proxying(t, listed(fixture.Port))
	u.route(fixture.Port, replying(t, true))
	u.resolve(fixture.PrivateAddress, fixture.Address)

	status := connectTo(t, p, fixture.Host)

	want := []string{net.JoinHostPort(fixture.Address, strconv.Itoa(fixture.Port))}
	// Require the tunnel to open on the outward address alone
	if status != http.StatusOK || !cmp.Equal(u.dials(), want) {
		t.Errorf("CONNECT %s = %d with dials %v, want %d and %v", fixture.Host, status, u.dials(), http.StatusOK, want)
	}
}

// An address inside a network that the allowlist names itself is reached, as the user chose it.
func TestProxyReachesAPrivateAddressTheAllowlistNames(t *testing.T) {
	p, u, _ := proxying(t, config.Host{Name: fixture.PrivateAddress, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	_ = connectTo(t, p, fixture.PrivateAddress)

	// Require the proxy to dial the named address
	if diff := cmp.Diff([]string{net.JoinHostPort(fixture.PrivateAddress, strconv.Itoa(fixture.Port))}, u.dials()); diff != "" {
		t.Errorf("dials (-want +got):\n%s", diff)
	}
}

// once lets the hosts through on the first question alone, as an allowlist whose entry goes right after the decision.
type once struct {
	proxy.Policy
	asked atomic.Bool
}

// Rule answers as the policy does the first time, and lets nothing through after.
func (o *once) Rule(network, host string, port int) (string, bool) {
	// Answer no after the first question
	if o.asked.Swap(true) {
		return "", false
	}
	return o.Policy.Rule(network, host, port)
}

// Plain web traffic is dialed with the rule its decision took, so the dial checks the address the decision let through.
func TestProxyDialsWithTheRuleTheDecisionTook(t *testing.T) {
	u := newUpstreams()
	hosts := []config.Host{{Name: fixture.PrivateAddress, Ports: []int{plainPort}, NeededBy: config.NeededBy{Run: []string{"user"}}}}
	p := proxy.New(proxy.Options{Policy: &once{Policy: (&config.Config{Hosts: hosts}).In(config.Run)}, Dial: u.dial, Resolver: u})
	t.Cleanup(func() { _ = p.Close() })

	_, _ = get(t, client(t, p), "http://"+fixture.PrivateAddress+"/")

	// Require the proxy to dial the address the decision let through
	if diff := cmp.Diff([]string{net.JoinHostPort(fixture.PrivateAddress, strconv.Itoa(plainPort))}, u.dials()); diff != "" {
		t.Errorf("dials (-want +got):\n%s", diff)
	}
}

// A plain request another entry lets through once the allowlist changes opens a connection of its own, as a connection
// carries only the requests the entry it was dialed under lets through.
func TestProxyDialsAnewForARequestAnotherEntryLetsThrough(t *testing.T) {
	u := newUpstreams()
	srv := replying(t, false)
	target := net.JoinHostPort(fixture.PrivateAddress, strconv.Itoa(plainPort))
	u.mu.Lock()
	u.routes[target] = srv.Listener.Addr().String()
	u.mu.Unlock()
	policy := &changing{}
	policy.to(config.Host{Name: fixture.PrivateAddress, Ports: []int{plainPort}, NeededBy: config.NeededBy{Run: []string{"user"}}})
	p := proxy.New(proxy.Options{Policy: policy, Dial: u.dial, Resolver: u})
	t.Cleanup(func() { _ = p.Close() })
	c := client(t, p)
	_, _ = get(t, c, "http://"+fixture.PrivateAddress+"/")
	policy.to(config.Host{Name: fixture.PrivateRange, Ports: []int{plainPort}, NeededBy: config.NeededBy{Run: []string{"user"}}})

	status, _ := get(t, c, "http://"+fixture.PrivateAddress+"/")

	// Require the second request on a connection of its own
	if diff := cmp.Diff([]string{target, target}, u.dials()); status != http.StatusOK || diff != "" {
		t.Errorf("GET after the change = %d, dials (-want +got):\n%s", status, diff)
	}
}

// An address the allowlist names that leads to a machine's own services or the metadata server is refused all the
// same.
func TestProxyRefusesAnAlwaysBlockedAddressTheAllowlistNames(t *testing.T) {
	// Try each always-blocked address on its own
	for _, addr := range []string{fixture.LoopbackAddress, fixture.MetadataAddress, fixture.LoopbackAddressV6, fixture.MetadataAddressV6} {
		t.Run(addr, func(t *testing.T) {
			p, u, _ := proxying(t, config.Host{Name: addr, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}})

			status := connectTo(t, p, addr)

			// Require a refusal before any dial
			if status != http.StatusForbidden || len(u.dials()) != 0 {
				t.Errorf("CONNECT %s = %d with dials %v, want %d and none", addr, status, u.dials(), http.StatusForbidden)
			}
		})
	}
}

// Plain web traffic to a listed name that resolves inward is refused before any dial.
func TestProxyRefusesPlainTrafficThatResolvesInward(t *testing.T) {
	p, u, _ := proxying(t, listed(plainPort))
	u.resolve(fixture.MetadataAddress)

	status, _ := get(t, client(t, p), "http://"+fixture.Host+"/")

	// Require a refusal before any dial
	if status != http.StatusForbidden || len(u.dials()) != 0 {
		t.Errorf("GET http://%s resolving to the metadata server = %d with dials %v, want %d and none", fixture.Host, status, u.dials(), http.StatusForbidden)
	}
}

// A proxy still waiting for its policy refuses every host from the first connection.
func TestProxyRefusesEverythingWithoutAPolicy(t *testing.T) {
	u := newUpstreams()
	u.route(fixture.Port, replying(t, true))
	p := proxy.New(proxy.Options{Dial: u.dial, Resolver: u})
	t.Cleanup(func() { _ = p.Close() })

	status := connectTo(t, p, fixture.Host)

	// Require a refusal before any dial
	if status != http.StatusForbidden || len(u.dials()) != 0 {
		t.Errorf("CONNECT %s without a policy = %d with dials %v, want %d and none", fixture.Host, status, u.dials(), http.StatusForbidden)
	}
}

// ranging starts a proxy whose allowlist holds the ranges on the listed port.
func ranging(t *testing.T, ranges ...string) (*proxy.Proxy, *upstreams, *bytes.Buffer) {
	t.Helper()
	hosts := make([]config.Host, len(ranges))
	// List every range on the port
	for i, r := range ranges {
		hosts[i] = config.Host{Name: r, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}}
	}
	return proxying(t, hosts...)
}

// An address inside a listed range is reached on the address itself, an IPv4-mapped one as the IPv4 address it wraps,
// and the decision names the narrowest range that let it through.
func TestProxyReachesAnAddressInsideAListedRange(t *testing.T) {
	// Ask for the address in each spelling
	for _, host := range []string{fixture.RangeAddress, "::ffff:" + fixture.RangeAddress} {
		t.Run(host, func(t *testing.T) {
			p, u, log := ranging(t, fixture.Range, fixture.InnerRange)

			_ = connectTo(t, p, host)

			// Require the proxy to dial the IPv4 address
			if diff := cmp.Diff([]string{net.JoinHostPort(fixture.RangeAddress, strconv.Itoa(fixture.Port))}, u.dials()); diff != "" {
				t.Errorf("dials (-want +got):\n%s", diff)
			}
			// Require the decision to name the narrowest range
			if want := "[rule:" + fixture.InnerRange + " phase:run]"; !strings.Contains(log.String(), want) {
				t.Errorf("log lacks %q:\n%s", want, log.String())
			}
		})
	}
}

// The always-blocked addresses stay refused under a range that holds them, and so does a private network under a range
// wider than it, before any dial.
func TestProxyRefusesBlockedAddressesARangeCovers(t *testing.T) {
	tests := map[string]struct {
		rule, addr string
	}{
		"benchmarking inside its own range":   {fixture.StandInRange, fixture.StandInAddress},
		"loopback inside its own range":       {fixture.LoopbackRange, fixture.LoopbackAddress},
		"metadata inside a link-local range":  {fixture.LinkLocalRange, fixture.MetadataAddress},
		"private network a wider range spans": {fixture.WiderThanPrivate, fixture.PrivateAddress},
		"shared network a wider range spans":  {fixture.WiderThanShared, fixture.SharedAddress},
	}
	// Try each rule on its own
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			p, u, log := ranging(t, tt.rule)

			status := connectTo(t, p, tt.addr)

			// Require a refusal before any dial
			if status != http.StatusForbidden || len(u.dials()) != 0 {
				t.Errorf("CONNECT %s under %s = %d with dials %v, want %d and none", tt.addr, tt.rule, status, u.dials(), http.StatusForbidden)
			}
			// Require the refusal named as inward
			if want := "[rule:inward phase:run]"; !strings.Contains(log.String(), want) {
				t.Errorf("log lacks %q:\n%s", want, log.String())
			}
		})
	}
}

// A range that lies inside a private network opens the addresses it holds, as the user named that network.
func TestProxyReachesAPrivateRangeTheAllowlistNames(t *testing.T) {
	p, u, _ := ranging(t, fixture.PrivateRange)

	_ = connectTo(t, p, fixture.PrivateAddress)

	// Require the proxy to dial the named address
	if diff := cmp.Diff([]string{net.JoinHostPort(fixture.PrivateAddress, strconv.Itoa(fixture.Port))}, u.dials()); diff != "" {
		t.Errorf("dials (-want +got):\n%s", diff)
	}
}

// An address takes an address entry alone, so a listed name that resolves to it leaves it refused.
func TestProxyRefusesAnAddressByTheNameItBelongsTo(t *testing.T) {
	p, u, _ := proxying(t, listed(fixture.Port))
	u.resolve(fixture.Address)

	status := connectTo(t, p, fixture.Address)

	// Require a refusal before any dial
	if status != http.StatusForbidden || len(u.dials()) != 0 {
		t.Errorf("CONNECT %s = %d with dials %v, want %d and none", fixture.Address, status, u.dials(), http.StatusForbidden)
	}
}

// The proxy asks for the secret of the entry that let a tunnel through, so an address takes the secret of the range
// that holds it.
func TestProxyAsksForTheSecretOfTheEntryThatLetsATunnelThrough(t *testing.T) {
	ca, _ := certtest.CA(t)
	u := newUpstreams()
	asked := make(chan string, 1)
	p := proxy.New(proxy.Options{
		Policy:    (&config.Config{Hosts: []config.Host{{Name: fixture.Range, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}}}}).In(config.Run),
		Dial:      u.dial,
		Resolver:  u,
		CA:        &ca,
		MarkerKey: fixture.MarkerKey,
		Secrets: func(rule string) []proxy.Secret {
			asked <- rule
			return nil
		},
	})
	t.Cleanup(func() { _ = p.Close() })

	_ = connectTo(t, p, fixture.RangeAddress)

	// Require the question to name the range, and to come while the tunnel opens
	select {
	case got := <-asked:
		// Report a question for another entry
		if got != fixture.Range {
			t.Errorf("secret asked for %q, want %q", got, fixture.Range)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("secret never asked for, want a question for %q", fixture.Range)
	}
}
