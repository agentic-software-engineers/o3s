package proxy_test

import (
	"bufio"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/capsule"
	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// datagrams is the host the allowlist opens to UDP as well on the port.
func datagrams(port int) config.Host {
	h := listed(port)
	h.UDP = true
	return h
}

// echoing is a UDP server that sends every datagram back, and hands back its address.
func echoing(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	// Stop when the server fails to listen
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		b := make([]byte, capsule.MaxDatagram)
		// Send every datagram back until the server closes
		for {
			n, from, err := pc.ReadFrom(b)
			// Stop once the server closes
			if err != nil {
				return
			}
			_, _ = pc.WriteTo(b[:n], from)
		}
	}()
	return pc.LocalAddr().String()
}

// routeTo sends the host's address on the port to the address given, the way route sends it to a test server.
func (u *upstreams) routeTo(host string, port int, to string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	// Give a host its own address the first time it is routed
	if _, ok := u.names[host]; !ok {
		u.names[host] = []netip.Addr{u.next}
		u.next = u.next.Next()
	}
	u.routes[net.JoinHostPort(u.names[host][0].String(), strconv.Itoa(port))] = to
}

// connectUDP asks the proxy for UDP to the host and port as RFC 9298 spells it over HTTP/1.1, and hands back the
// answer's status with the stream and its reader for the capsules that follow.
func connectUDP(t *testing.T, p *proxy.Proxy, host string, port int) (int, *bufio.Reader, net.Conn) {
	t.Helper()
	path := "/.well-known/masque/udp/" + url.PathEscape(host) + "/" + strconv.Itoa(port) + "/"
	return rawRequest(t, p, "GET "+path+" HTTP/1.1\r\nHost: proxy.invalid\r\nConnection: Upgrade\r\nUpgrade: connect-udp\r\nCapsule-Protocol: ?1\r\n\r\n")
}

// A host the allowlist opens to UDP gets the cage's datagrams, and its answers come back, each in a capsule.
func TestProxyCarriesDatagramsToAHostThatOpensUDP(t *testing.T) {
	p, u, log := proxying(t, datagrams(fixture.Port))
	u.routeTo(fixture.Host, fixture.Port, echoing(t))
	sent := []string{fixture.Message, fixture.Reply}

	status, r, c := connectUDP(t, p, fixture.Host, fixture.Port)
	var got []string
	// Send every datagram and read its echo
	for _, d := range sent {
		_ = capsule.WriteDatagram(c, []byte(d))
		back, err := capsule.ReadDatagram(r)
		// Stop at an echo that fails to arrive
		if err != nil {
			t.Fatalf("ReadDatagram() = %v", err)
		}
		got = append(got, string(back))
	}

	// Require the switch to datagrams, every echo in order, and the tunnel logged as UDP
	if status != http.StatusSwitchingProtocols || strings.Join(got, "|") != strings.Join(sent, "|") || !strings.Contains(log.String(), fixture.Host+":"+strconv.Itoa(fixture.Port)+"/udp") {
		t.Errorf("status %d, echoes %q, log:\n%s\nwant %d, %q and the tunnel as UDP", status, got, log, http.StatusSwitchingProtocols, sent)
	}
}

// A host the allowlist opens to streams alone gets no datagrams, refused before the proxy reaches out to it.
func TestProxyRefusesDatagramsToAHostOpenToStreams(t *testing.T) {
	p, u, _ := proxying(t, listed(fixture.Port))
	u.routeTo(fixture.Host, fixture.Port, echoing(t))

	status, _, _ := connectUDP(t, p, fixture.Host, fixture.Port)

	// Require a refusal and no dial at all
	if status != http.StatusForbidden || len(u.dials()) != 0 {
		t.Errorf("status %d, dials %v, want %d and none", status, u.dials(), http.StatusForbidden)
	}
}

// sealing starts a proxy whose listed host opens to datagrams and binds a secret, with an echo behind it.
func sealing(t *testing.T) (*proxy.Proxy, *upstreams) {
	t.Helper()
	ca, _ := certtest.CA(t)
	u := newUpstreams()
	u.routeTo(fixture.Host, fixture.Port, echoing(t))
	logger := slog.New(slog.DiscardHandler)
	p := proxy.New(proxy.Options{
		Policy:    (&config.Config{Hosts: []config.Host{datagrams(fixture.Port)}}).In(config.Run),
		Dial:      u.dial,
		Resolver:  u,
		Log:       logger,
		Audit:     audit.New(audit.Options{Log: logger}).In(config.Run),
		CA:        &ca,
		MarkerKey: fixture.MarkerKey,
		Secrets: func(rule string) []proxy.Secret {
			// Bind the secret to the listed host alone
			if rule != fixture.Host {
				return nil
			}
			return []proxy.Secret{{Name: fixture.Secret, Value: fixture.SecretValue, Sites: []string{"header"}}}
		},
	})
	t.Cleanup(func() { _ = p.Close() })
	return p, u
}

// A host whose secret the proxy places gets no datagrams, so its client falls back to streams the proxy reads.
func TestProxyRefusesDatagramsToAHostWithASecret(t *testing.T) {
	p, u := sealing(t)

	status, r, _ := connectUDP(t, p, fixture.Host, fixture.Port)
	reason, _ := io.ReadAll(io.LimitReader(r, 512))

	// Require a refusal that names the secret, and no dial at all
	if status != http.StatusForbidden || !strings.Contains(string(reason), "secret") || len(u.dials()) != 0 {
		t.Errorf("status %d, reason %q, dials %v, want %d naming the secret and none", status, reason, u.dials(), http.StatusForbidden)
	}
}

// Datagrams to a host whose secret the proxy places are refused with the sealed verdict.
func TestProxyNamesTheSealedVerdictOfRefusedDatagrams(t *testing.T) {
	p, _ := sealing(t)
	path := "/.well-known/masque/udp/" + fixture.Host + "/" + strconv.Itoa(fixture.Port) + "/"

	status, verdict, _ := refusalOf(t, p, "GET "+path+" HTTP/1.1\r\nHost: proxy.invalid\r\nConnection: Upgrade\r\nUpgrade: connect-udp\r\nCapsule-Protocol: ?1\r\n\r\n")

	// Require the refusal with the sealed verdict
	if status != http.StatusForbidden || verdict != audit.Sealed {
		t.Errorf("UDP to %s = %d %q, want %d %q", fixture.Host, status, verdict, http.StatusForbidden, audit.Sealed)
	}
}

// A request for UDP that names no host and port is turned away as malformed.
func TestProxyRefusesDatagramsWithoutAHostAndPort(t *testing.T) {
	p, _, _ := proxying(t, datagrams(fixture.Port))

	status, _, _ := rawRequest(t, p, "GET /.well-known/masque/udp/"+fixture.Host+"/ HTTP/1.1\r\nHost: proxy.invalid\r\nConnection: Upgrade\r\nUpgrade: connect-udp\r\n\r\n")

	// Require the request turned away as malformed
	if status != http.StatusBadRequest {
		t.Errorf("status %d, want %d", status, http.StatusBadRequest)
	}
}
