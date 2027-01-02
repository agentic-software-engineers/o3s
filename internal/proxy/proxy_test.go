package proxy_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
)

// plainPort is the port plain web traffic takes.
const plainPort = 80

// upstreams stands in for the internet: it resolves each name it knows to an address, each address and port leads to
// a test server, and every dial is noted.
type upstreams struct {
	mu     sync.Mutex
	names  map[string][]netip.Addr
	next   netip.Addr
	routes map[string]string
	dialed []string
}

// newUpstreams makes an internet that knows no name yet.
func newUpstreams() *upstreams {
	return &upstreams{names: map[string][]netip.Addr{}, next: netip.MustParseAddr(fixture.Address), routes: map[string]string{}}
}

// route sends the listed host on the port to the test server.
func (u *upstreams) route(port int, srv *httptest.Server) {
	u.routeHost(fixture.Host, port, srv)
}

// routeHost gives the host an address of its own where it has none, and sends that address on the port to the test
// server.
func (u *upstreams) routeHost(host string, port int, srv *httptest.Server) {
	u.mu.Lock()
	defer u.mu.Unlock()
	// Give a host its own address the first time it is routed
	if _, ok := u.names[host]; !ok {
		u.names[host] = []netip.Addr{u.next}
		u.next = u.next.Next()
	}
	u.routes[net.JoinHostPort(u.names[host][0].String(), strconv.Itoa(port))] = srv.Listener.Addr().String()
}

// resolve makes the listed host resolve to the addresses.
func (u *upstreams) resolve(addrs ...string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.names[fixture.Host] = nil
	// Keep each address in the order given
	for _, a := range addrs {
		u.names[fixture.Host] = append(u.names[fixture.Host], netip.MustParseAddr(a))
	}
}

// LookupNetIP answers with the addresses the host resolves to, and fails for an unknown name.
func (u *upstreams) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	addrs, ok := u.names[host]
	// Fail as an unknown name would
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return addrs, nil
}

// dial reaches the test server the address leads to, and fails for an unknown address.
func (u *upstreams) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	u.mu.Lock()
	u.dialed = append(u.dialed, addr)
	to, ok := u.routes[addr]
	u.mu.Unlock()
	// Fail as an unreachable host would
	if !ok {
		return nil, fmt.Errorf("dial %s: no route to host", addr)
	}
	var d net.Dialer
	return d.DialContext(ctx, network, to)
}

// dials hands back every address the proxy dialed.
func (u *upstreams) dials() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.dialed...)
}

// proxying starts a proxy that lets the hosts through, over upstreams no test server answers yet, and logs its
// diagnostics and the short line of every decision to the buffer, as the host's log takes them.
func proxying(t *testing.T, hosts ...config.Host) (*proxy.Proxy, *upstreams, *bytes.Buffer) {
	t.Helper()
	u := newUpstreams()
	var log bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&syncWriter{w: &log}, nil))
	p := proxy.New(proxy.Options{
		Policy:   (&config.Config{Hosts: hosts}).In(config.Run),
		Dial:     u.dial,
		Resolver: u,
		Log:      logger,
		Audit:    audit.New(audit.Options{Log: logger}).In(config.Run),
	})
	t.Cleanup(func() { _ = p.Close() })
	return p, u, &log
}

// changing is a policy the test changes while the proxy runs, as the allowlist of a running home changes.
type changing struct {
	mu     sync.Mutex
	policy proxy.Policy
}

// to makes the policy the one the hosts of the config set.
func (s *changing) to(hosts ...config.Host) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.policy = (&config.Config{Hosts: hosts}).In(config.Run)
}

// Rule answers as the policy of the moment does.
func (s *changing) Rule(network, host string, port int) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.policy.Rule(network, host, port)
}

// syncWriter lets the proxy's goroutines write the log one at a time.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

// Write writes the bytes while no other write runs.
func (s *syncWriter) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(b)
}

// connect hands back a connection to the proxy, as the relay would hand the proxy the cage's connection.
func connect(t *testing.T, p *proxy.Proxy) net.Conn {
	t.Helper()
	cage, host := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer host.Close()
		p.Handle(ctx, host)
	}()
	t.Cleanup(func() {
		cancel()
		_ = cage.Close()
		<-done
	})
	return cage
}

// client is a web client in the cage that goes through the proxy and trusts the test servers.
func client(t *testing.T, p *proxy.Proxy, servers ...*httptest.Server) *http.Client {
	t.Helper()
	roots := x509.NewCertPool()
	// Trust each test server's certificate
	for _, s := range servers {
		roots.AddCert(s.Certificate())
	}
	tr := &http.Transport{
		Proxy:             http.ProxyURL(&url.URL{Scheme: "http", Host: "proxy.invalid"}),
		DialContext:       func(context.Context, string, string) (net.Conn, error) { return connect(t, p), nil },
		TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2: true,
	}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: clientTimeout(t)}
}

// reportMargin is how long before the test run's deadline a client gives up, so the test still reports its own failure.
const reportMargin = 10 * time.Second

// openTimeout is how long a client waits for an answer where the test run names no deadline.
const openTimeout = time.Minute

// clientTimeout is how long a test's client waits for an answer: up to the run's deadline less the margin to report,
// so a slow machine under the race detector still finishes, and openTimeout where the run names no deadline.
func clientTimeout(t *testing.T) time.Duration {
	t.Helper()
	deadline, ok := t.Deadline()
	// Wait the open timeout where the run names no deadline
	if !ok {
		return openTimeout
	}
	return max(time.Until(deadline)-reportMargin, time.Second)
}

// replying is a test server that answers every request with the reply.
func replying(t *testing.T, tlsOn bool) *httptest.Server {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, fixture.Reply)
	}))
	// Serve over TLS with HTTP/2 where the test asks
	if tlsOn {
		s.EnableHTTP2 = true
		s.StartTLS()
	} else {
		s.Start()
	}
	t.Cleanup(s.Close)
	return s
}

// listed is the host the allowlist lets through on the ports.
func listed(ports ...int) config.Host {
	return config.Host{Name: fixture.Host, Ports: ports, NeededBy: config.NeededBy{Run: []string{"user"}}}
}

// get fetches the address and hands back its status and body.
func get(t *testing.T, c *http.Client, addr string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, addr, nil)
	// Stop when the request fails to build
	if err != nil {
		t.Fatalf("Setup: NewRequest(%s) = %v", addr, err)
	}
	resp, err := c.Do(req)
	// Report a fetch that fails before any answer
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// rawRequest writes a request to the proxy as the cage would, and hands back the answer's status with the connection
// and its reader for what follows.
func rawRequest(t *testing.T, p *proxy.Proxy, request string) (int, *bufio.Reader, net.Conn) {
	t.Helper()
	c := connect(t, p)
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	go func() { _, _ = io.WriteString(c, request) }()
	r := bufio.NewReader(c)
	resp, err := http.ReadResponse(r, nil)
	// Stop when the proxy gives no answer
	if err != nil {
		t.Fatalf("read the proxy's answer = %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp.StatusCode, r, c
}

// refusalOf sends the request as written to the proxy and hands back the status, the verdict and the text of its
// answer.
func refusalOf(t *testing.T, p *proxy.Proxy, request string) (int, string, string) {
	t.Helper()
	c := connect(t, p)
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	go func() { _, _ = io.WriteString(c, request) }()
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	// Stop when the proxy gives no answer
	if err != nil {
		t.Fatalf("read the proxy's answer = %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get(refusal.Header), string(body)
}

// A listed host answers through the tunnel the cage opens to it.
func TestProxyTunnelsToAListedHost(t *testing.T) {
	p, u, _ := proxying(t, listed(fixture.Port))
	s := replying(t, true)
	u.route(fixture.Port, s)

	status, body := get(t, client(t, p, s), "https://"+fixture.Host+"/")

	// Require the host's own answer
	if status != http.StatusOK || body != fixture.Reply {
		t.Errorf("GET https://%s = %d %q, want %d %q", fixture.Host, status, body, http.StatusOK, fixture.Reply)
	}
}

// A host the allowlist lacks is refused before the proxy reaches out to it.
func TestProxyRefusesATunnelToAnUnlistedHost(t *testing.T) {
	p, u, _ := proxying(t, listed(fixture.Port))
	addr := net.JoinHostPort(fixture.RefusedName, strconv.Itoa(fixture.Port))

	status, _, _ := rawRequest(t, p, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")

	// Require a refusal and no dial at all
	if status != http.StatusForbidden || len(u.dials()) != 0 {
		t.Errorf("CONNECT %s = %d with dials %v, want %d and none", addr, status, u.dials(), http.StatusForbidden)
	}
}

// A listed host is refused on a port the allowlist keeps closed for it.
func TestProxyRefusesAListedHostOnAnotherPort(t *testing.T) {
	p, u, _ := proxying(t, listed(fixture.Port))
	addr := net.JoinHostPort(fixture.Host, strconv.Itoa(fixture.OtherPort))

	status, _, _ := rawRequest(t, p, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")

	// Require a refusal and no dial at all
	if status != http.StatusForbidden || len(u.dials()) != 0 {
		t.Errorf("CONNECT %s = %d with dials %v, want %d and none", addr, status, u.dials(), http.StatusForbidden)
	}
}

// A name in capitals or with its closing dot matches the host the allowlist names.
func TestProxyMatchesANameInAnySpelling(t *testing.T) {
	p, u, _ := proxying(t, listed(fixture.Port))
	s := replying(t, true)
	u.route(fixture.Port, s)
	addr := net.JoinHostPort(strings.ToUpper(fixture.Host)+".", strconv.Itoa(fixture.Port))

	status, _, _ := rawRequest(t, p, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")

	want := []string{net.JoinHostPort(fixture.Address, strconv.Itoa(fixture.Port))}
	// Require the tunnel to open to the name the allowlist knows
	if status != http.StatusOK || !cmp.Equal(u.dials(), want) {
		t.Errorf("CONNECT %s = %d with dials %v, want %d and %v", addr, status, u.dials(), http.StatusOK, want)
	}
}

// A tunnel that names no port is turned away as malformed.
func TestProxyRefusesATunnelWithoutAPort(t *testing.T) {
	p, _, _ := proxying(t, listed(fixture.Port))

	status, _, _ := rawRequest(t, p, "CONNECT "+fixture.Host+" HTTP/1.1\r\nHost: "+fixture.Host+"\r\n\r\n")

	// Require the request to be called malformed
	if status != http.StatusBadRequest {
		t.Errorf("CONNECT %s = %d, want %d", fixture.Host, status, http.StatusBadRequest)
	}
}

// A listed host out of reach is reported as 502 Bad Gateway.
func TestProxyReportsAnUnreachableHost(t *testing.T) {
	p, _, _ := proxying(t, listed(fixture.Port))
	addr := net.JoinHostPort(fixture.Host, strconv.Itoa(fixture.Port))

	status, _, _ := rawRequest(t, p, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")

	// Require the 502 Bad Gateway status
	if status != http.StatusBadGateway {
		t.Errorf("CONNECT %s to nowhere = %d, want %d", addr, status, http.StatusBadGateway)
	}
}

// A tunnel the allowlist turns away names its verdict in the answer.
func TestProxyNamesTheVerdictOfARefusedTunnel(t *testing.T) {
	p, _, _ := proxying(t, listed(fixture.Port))
	addr := net.JoinHostPort(fixture.RefusedName, strconv.Itoa(fixture.Port))

	status, verdict, _ := refusalOf(t, p, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")

	// Require the refusal with the allowlist's verdict
	if status != http.StatusForbidden || verdict != audit.Unlisted {
		t.Errorf("CONNECT %s = %d %q, want %d %q", addr, status, verdict, http.StatusForbidden, audit.Unlisted)
	}
}

// A listed host out of reach is named in the answer, with the verdict that it stayed unreached.
func TestProxyNamesAnUnreachableHostInItsAnswer(t *testing.T) {
	p, _, _ := proxying(t, listed(fixture.Port))
	addr := net.JoinHostPort(fixture.Host, strconv.Itoa(fixture.Port))

	_, verdict, body := refusalOf(t, p, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")

	// Require the host in the reason and the verdict
	if verdict != audit.Unreachable || !strings.Contains(body, addr) {
		t.Errorf("CONNECT %s to nowhere = %q %q, want %q and the host", addr, verdict, body, audit.Unreachable)
	}
}

// HTTP/2 runs inside a tunnel to a listed host.
func TestProxyCarriesHTTP2ThroughTheTunnel(t *testing.T) {
	p, u, _ := proxying(t, listed(fixture.Port))
	s := replying(t, true)
	u.route(fixture.Port, s)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+fixture.Host+"/", nil)

	resp, err := client(t, p, s).Do(req)

	// Require an answer
	if err != nil {
		t.Fatalf("GET https://%s = %v, want an answer", fixture.Host, err)
	}
	_ = resp.Body.Close()
	// Require the answer to come over HTTP/2
	if resp.ProtoMajor != 2 {
		t.Errorf("GET https://%s came over %s, want HTTP/2", fixture.Host, resp.Proto)
	}
}

// Plain web traffic to a listed host is forwarded.
func TestProxyForwardsPlainTrafficToAListedHost(t *testing.T) {
	p, u, _ := proxying(t, listed(plainPort))
	s := replying(t, false)
	u.route(plainPort, s)

	status, body := get(t, client(t, p), "http://"+fixture.Host+"/")

	// Require the host's own answer
	if status != http.StatusOK || body != fixture.Reply {
		t.Errorf("GET http://%s = %d %q, want %d %q", fixture.Host, status, body, http.StatusOK, fixture.Reply)
	}
}

// Plain web traffic to a host the allowlist lacks is refused before the proxy reaches out to it.
func TestProxyRefusesPlainTrafficToAnUnlistedHost(t *testing.T) {
	p, u, _ := proxying(t, listed(plainPort))

	status, _ := get(t, client(t, p), "http://"+fixture.RefusedName+"/")

	// Require a refusal and no dial at all
	if status != http.StatusForbidden || len(u.dials()) != 0 {
		t.Errorf("GET http://%s = %d with dials %v, want %d and none", fixture.RefusedName, status, u.dials(), http.StatusForbidden)
	}
}

// A request for TLS that comes without a tunnel is turned away, since the proxy reaches TLS hosts through tunnels alone.
func TestProxyRefusesTLSWithoutATunnel(t *testing.T) {
	p, u, _ := proxying(t, listed(fixture.Port))

	status, _, _ := rawRequest(t, p, "GET https://"+fixture.Host+"/ HTTP/1.1\r\nHost: "+fixture.Host+"\r\n\r\n")

	// Require the request to be called malformed and no dial at all
	if status != http.StatusBadRequest || len(u.dials()) != 0 {
		t.Errorf("GET https://%s = %d with dials %v, want %d and none", fixture.Host, status, u.dials(), http.StatusBadRequest)
	}
}

// A request that names no host, as one meant for a server rather than a proxy, is turned away as malformed.
func TestProxyRefusesARequestWithoutAHost(t *testing.T) {
	p, u, _ := proxying(t, listed(plainPort))

	status, _, _ := rawRequest(t, p, "GET / HTTP/1.1\r\nHost: "+fixture.Host+"\r\n\r\n")

	// Require the request to be called malformed and no dial at all
	if status != http.StatusBadRequest || len(u.dials()) != 0 {
		t.Errorf("GET / = %d with dials %v, want %d and none", status, u.dials(), http.StatusBadRequest)
	}
}

// An upload that waits for leave to continue reaches a listed host whole.
func TestProxyCarriesAnUploadThatWaitsToContinue(t *testing.T) {
	p, u, _ := proxying(t, listed(plainPort))
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		_, _ = fmt.Fprint(w, n)
	}))
	t.Cleanup(s.Close)
	u.route(plainPort, s)
	c := client(t, p)
	c.Transport.(*http.Transport).ExpectContinueTimeout = 5 * time.Second
	body := bytes.Repeat([]byte(fixture.Message), 1<<16)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+fixture.Host+"/", bytes.NewReader(body))
	req.Header.Set("Expect", "100-continue")

	resp, err := c.Do(req)

	// Require an answer
	if err != nil {
		t.Fatalf("POST http://%s = %v, want an answer", fixture.Host, err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	// Require the host to count every byte sent
	if want := strconv.Itoa(len(body)); string(got) != want {
		t.Errorf("host counted %s bytes, want %s", got, want)
	}
}

// upgrade is one switch of protocols kubectl exec asks for, with the header that names its version.
type upgrade struct {
	method, token, header, version string
}

// upgrades are the switches kubectl exec asks for: a WebSocket first, and SPDY where the WebSocket fails to open.
var upgrades = map[string]upgrade{
	"WebSocket": {http.MethodGet, "websocket", "Sec-WebSocket-Protocol", "v5.channel.k8s.io"},
	"SPDY":      {http.MethodPost, "SPDY/3.1", "X-Stream-Protocol-Version", "v4.channel.k8s.io"},
}

// request is the upgrade's request for the target, as the cage sends it.
func (u upgrade) request(target string) string {
	return u.method + " " + target + " HTTP/1.1\r\nHost: " + fixture.Host + "\r\nConnection: Upgrade\r\nUpgrade: " +
		u.token + "\r\n" + u.header + ": " + u.version + "\r\n\r\n"
}

// switching answers an upgrade the way a cluster's API does: it switches to the protocol asked for, names the
// version asked for back, reads the message and sends the reply.
func switching(w http.ResponseWriter, r *http.Request) {
	c, rw, err := http.NewResponseController(w).Hijack()
	// Leave a connection that stays the server's
	if err != nil {
		return
	}
	defer c.Close()
	version := ""
	// Name back the version of whichever upgrade asked for one
	for _, u := range upgrades {
		// Take the version header the request carries
		if v := r.Header.Get(u.header); v != "" {
			version = u.header + ": " + v + "\r\n"
		}
	}
	_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + r.Header.Get("Upgrade") +
		"\r\n" + version + "\r\n")
	_ = rw.Flush()
	b := make([]byte, len(fixture.Message))
	_, _ = io.ReadFull(rw, b)
	_, _ = c.Write([]byte(fixture.Reply))
}

// Each upgrade kubectl exec asks for switches protocols at a listed host, keeps its version both ways and carries
// bytes both ways.
func TestProxyCarriesEveryUpgradeKubectlExecAsksFor(t *testing.T) {
	// Try each upgrade
	for name, u := range upgrades {
		t.Run(name, func(t *testing.T) {
			p, up, _ := proxying(t, listed(plainPort))
			s := httptest.NewServer(http.HandlerFunc(switching))
			t.Cleanup(s.Close)
			up.route(plainPort, s)
			c := connect(t, p)
			_ = c.SetDeadline(time.Now().Add(5 * time.Second))
			go func() { _, _ = io.WriteString(c, u.request("http://"+fixture.Host+"/")) }()
			r := bufio.NewReader(c)
			resp, err := http.ReadResponse(r, nil)
			// Stop when the proxy gives no answer
			if err != nil {
				t.Fatalf("read the proxy's answer = %v", err)
			}
			defer resp.Body.Close()

			_, _ = c.Write([]byte(fixture.Message))
			got := make([]byte, len(fixture.Reply))
			_, err = io.ReadFull(r, got)

			// Require the switch to the protocol, its version and the host's reply after it
			if resp.StatusCode != http.StatusSwitchingProtocols || resp.Header.Get("Upgrade") != u.token ||
				resp.Header.Get(u.header) != u.version || err != nil || string(got) != fixture.Reply {
				t.Errorf("%s = %d to %q in %q, read %q, %v, want %d to %q in %q and %q", name, resp.StatusCode,
					resp.Header.Get("Upgrade"), resp.Header.Get(u.header), got, err, http.StatusSwitchingProtocols, u.token,
					u.version, fixture.Reply)
			}
		})
	}
}

// Requests to a listed host share one connection to it rather than opening one each.
func TestProxyReusesItsConnectionToAHost(t *testing.T) {
	p, u, _ := proxying(t, listed(plainPort))
	var opened atomic.Int32
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, fixture.Reply)
	}))
	s.Config.ConnState = func(_ net.Conn, st http.ConnState) {
		// Count each connection the proxy opens
		if st == http.StateNew {
			opened.Add(1)
		}
	}
	s.Start()
	t.Cleanup(s.Close)
	u.route(plainPort, s)
	c := client(t, p)

	// Fetch the host a few times
	for range 3 {
		_, _ = get(t, c, "http://"+fixture.Host+"/")
	}

	// Require one connection for every request
	if n := opened.Load(); n != 1 {
		t.Errorf("proxy opened %d connections to the host, want 1", n)
	}
}

// messages reads the message of every record the log holds.
func messages(t *testing.T, log *bytes.Buffer) []string {
	t.Helper()
	var out []string
	// Read every record the log holds
	for line := range strings.Lines(log.String()) {
		var rec struct{ Msg string }
		// Stop at a record that is no JSON
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log record %q: %v", line, err)
		}
		out = append(out, rec.Msg)
	}
	return out
}

// Every decision the proxy takes leaves one line in the log, allowed and refused alike.
func TestProxyLogsEveryDecisionOnce(t *testing.T) {
	refusedTunnel := net.JoinHostPort(fixture.RefusedName, strconv.Itoa(fixture.Port))
	decisions := map[string]struct {
		ask  func(t *testing.T, p *proxy.Proxy, u *upstreams)
		want []string
	}{
		"allowed plain request": {
			ask: func(t *testing.T, p *proxy.Proxy, u *upstreams) {
				t.Helper()
				u.route(plainPort, replying(t, false))
				_, _ = get(t, client(t, p), "http://"+fixture.Host+"/")
			},
			want: []string{"HTTP:GET ALLOWED GET http://" + fixture.Host + "/ [rule:" + fixture.Host + " phase:run]"},
		},
		"allowed tunnel": {
			ask: func(t *testing.T, p *proxy.Proxy, u *upstreams) {
				t.Helper()
				s := replying(t, true)
				u.route(fixture.Port, s)
				_, _ = get(t, client(t, p, s), "https://"+fixture.Host+"/")
			},
			want: []string{"NET:OPEN ALLOWED " + fixture.Host + ":443 [rule:" + fixture.Host + " phase:run]"},
		},
		"inward tunnel": {
			ask: func(t *testing.T, p *proxy.Proxy, u *upstreams) {
				t.Helper()
				u.resolve(fixture.PrivateAddress)
				_ = connectTo(t, p, fixture.Host)
			},
			want: []string{"NET:REFUSE DENIED " + fixture.Host + ":443 [rule:inward phase:run]"},
		},
		"inward plain request": {
			ask: func(t *testing.T, p *proxy.Proxy, u *upstreams) {
				t.Helper()
				u.resolve(fixture.PrivateAddress)
				_, _ = get(t, client(t, p), "http://"+fixture.Host+"/")
			},
			want: []string{"HTTP:GET DENIED GET http://" + fixture.Host + "/ [rule:inward phase:run]"},
		},
		"unreachable tunnel": {
			ask: func(t *testing.T, p *proxy.Proxy, _ *upstreams) {
				t.Helper()
				_ = connectTo(t, p, fixture.Host)
			},
			want: []string{"NET:FAIL ALLOWED " + fixture.Host + ":443 [rule:" + fixture.Host + " phase:run]", "unreachable"},
		},
		"refused plain request": {
			ask: func(t *testing.T, p *proxy.Proxy, _ *upstreams) {
				t.Helper()
				_, _ = get(t, client(t, p), "http://"+fixture.RefusedName+"/")
			},
			want: []string{"HTTP:GET DENIED GET http://" + fixture.RefusedName + "/ [rule:unlisted phase:run]"},
		},
		"refused tunnel": {
			ask: func(t *testing.T, p *proxy.Proxy, _ *upstreams) {
				t.Helper()
				_, _, _ = rawRequest(t, p, "CONNECT "+refusedTunnel+" HTTP/1.1\r\nHost: "+refusedTunnel+"\r\n\r\n")
			},
			want: []string{"NET:REFUSE DENIED " + refusedTunnel + " [rule:unlisted phase:run]"},
		},
	}
	// Ask for every decision with a proxy of its own
	for name, d := range decisions {
		t.Run(name, func(t *testing.T) {
			p, u, log := proxying(t, listed(fixture.Port, plainPort))

			d.ask(t, p, u)

			// Require one line for every decision and nothing more
			if diff := cmp.Diff(d.want, messages(t, log)); diff != "" {
				t.Errorf("log (-want +got):\n%s", diff)
			}
		})
	}
}

// The event of an opened tunnel names the address the proxy connected to beside the host's name.
func TestProxyNamesTheAddressItConnectedTo(t *testing.T) {
	u := newUpstreams()
	u.route(fixture.Port, replying(t, true))
	var file bytes.Buffer
	rec := audit.New(audit.Options{File: &syncWriter{w: &file}, OCSF: func() bool { return true }})
	p := proxy.New(proxy.Options{Policy: (&config.Config{Hosts: []config.Host{listed(fixture.Port)}}).In(config.Run), Dial: u.dial, Resolver: u, Audit: rec.In(config.Run)})
	t.Cleanup(func() { _ = p.Close() })

	_ = connectTo(t, p, fixture.Host)

	var e struct {
		DstEndpoint map[string]any `json:"dst_endpoint"`
	}
	_ = json.Unmarshal(file.Bytes(), &e)
	want := map[string]any{"hostname": fixture.Host, "ip": fixture.Address, "port": float64(fixture.Port)}
	// Require the host's name, the connected address and the port
	if diff := cmp.Diff(want, e.DstEndpoint); diff != "" || strings.Count(file.String(), "\n") != 1 {
		t.Errorf("dst_endpoint (-want +got):\n%s\naudit file:\n%s", diff, file.String())
	}
}

// Ending the context ends the cage's connection, even halfway through a request.
func TestHandleReturnsWhenTheContextEnds(t *testing.T) {
	p, _, _ := proxying(t)
	cage, host := net.Pipe()
	t.Cleanup(func() { _ = cage.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Handle(ctx, host)
	}()
	_ = cage.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(cage, "GET http://"+fixture.Host+"/ HTTP/1.1\r\n")

	cancel()

	// Require Handle to return soon after
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Handle still runs after its context ended")
	}
}

// A closed proxy turns the cage's connections away at once.
func TestHandleReturnsOnceTheProxyCloses(t *testing.T) {
	p, _, _ := proxying(t)
	_ = p.Close()
	cage, host := net.Pipe()
	t.Cleanup(func() { _ = cage.Close() })
	done := make(chan struct{})

	go func() {
		defer close(done)
		p.Handle(t.Context(), host)
	}()

	// Require Handle to return without serving
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Handle still runs on a closed proxy")
	}
}
