//go:build unix

package cagebridge_test

import (
	"context"
	"net"
	"path/filepath"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/cagebridge"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// typedQuery builds a DNS query for the name and record type.
func typedQuery(t *testing.T, name string, typ dnsmessage.Type) []byte {
	t.Helper()
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 9, RecursionDesired: true})
	_ = b.StartQuestions()
	_ = b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(name + "."), Type: typ, Class: dnsmessage.ClassINET})
	msg, err := b.Finish()
	// Stop when the query fails to pack
	if err != nil {
		t.Fatalf("Setup: query = %v", err)
	}
	return msg
}

// naming answers UDP queries on a loopback port with the proxy's name held by the bridge, every other through the socket.
func naming(t *testing.T, sock string, at net.IP) net.PacketConn {
	t.Helper()
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	// Stop when the loopback port fails to listen
	if err != nil {
		t.Fatalf("Setup: ListenPacket = %v", err)
	}
	names := cagebridge.ProxyName(fixture.HeldName, func(net.IP) (net.IP, bool) { return at, at != nil })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = cagebridge.Datagrams(ctx, pc, sock, names)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return pc
}

// The proxy's name resolves to the cage's address on the asker's network, with no trip to the socket.
func TestProxyNameAnswersTheAddressFacingTheAsker(t *testing.T) {
	pc := naming(t, filepath.Join(sockettest.Dir(t), "dns.sock"), net.ParseIP(fixture.Gateway))

	m := askUDP(t, pc, typedQuery(t, fixture.HeldName, dnsmessage.TypeA))

	// Require one A record with the facing address
	if len(m.Answers) != 1 {
		t.Fatalf("answers = %v, want one", m.Answers)
	}
	a, ok := m.Answers[0].Body.(*dnsmessage.AResource)
	// Report another record or address
	if !ok || net.IP(a.A[:]).String() != fixture.Gateway || m.RCode != dnsmessage.RCodeSuccess {
		t.Errorf("answer = %v, %v, want A %s", m.Answers[0].Body, m.RCode, fixture.Gateway)
	}
}

// Another record type for the proxy's name comes back empty and successful, so a resolver takes the address alone.
func TestProxyNameAnswersOtherTypesEmpty(t *testing.T) {
	pc := naming(t, filepath.Join(sockettest.Dir(t), "dns.sock"), net.ParseIP(fixture.Gateway))

	m := askUDP(t, pc, typedQuery(t, fixture.HeldName, dnsmessage.TypeAAAA))

	// Require a successful answer with no records
	if m.RCode != dnsmessage.RCodeSuccess || len(m.Answers) != 0 {
		t.Errorf("AAAA answer = %v with %d records, want success and none", m.RCode, len(m.Answers))
	}
}

// Every other name goes on to the socket.
func TestProxyNamePassesOtherNamesOn(t *testing.T) {
	sock := filepath.Join(sockettest.Dir(t), "dns.sock")
	dnsServer(t, sock, 300)
	pc := naming(t, sock, net.ParseIP(fixture.Gateway))

	m := askUDP(t, pc, query(t, fixture.OtherHost, 0))

	// Require the socket's answer
	if len(m.Answers) == 0 {
		t.Errorf("answer for %s holds no records, want the socket's", fixture.OtherHost)
	}
}

// The facing address is the cage's own address on the network that holds the asker.
func TestFacingFindsTheNetworkThatHoldsTheAsker(t *testing.T) {
	addrs := []net.Addr{
		&net.IPNet{IP: net.IPv4(127, 0, 0, 1), Mask: net.CIDRMask(8, 32)},
		&net.IPNet{IP: net.ParseIP(fixture.Gateway), Mask: net.CIDRMask(24, 32)},
		&net.IPNet{IP: net.ParseIP(fixture.Address), Mask: net.CIDRMask(24, 32)},
	}
	outside, _, _ := net.ParseCIDR(fixture.Range)
	tests := map[string]string{fixture.Source: fixture.Gateway, fixture.Address: fixture.Address, "127.0.0.1": "127.0.0.1", outside.String(): ""}
	// Look up every asker
	for asker, want := range tests {
		got, ok := cagebridge.FacingIn(addrs, net.ParseIP(asker))

		// Report an address that differs
		if (want == "") == ok || (ok && got.String() != want) {
			t.Errorf("FacingIn(%s) = %v, %v, want %q", asker, got, ok, want)
		}
	}
}
