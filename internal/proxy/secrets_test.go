package proxy_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
)

// strictValidity is the longest a server certificate may last for the strictest clients.
const strictValidity = 397 * 24 * time.Hour

// received is what a host read from one request.
type received struct {
	Header http.Header
	Query  string
	Body   string
}

// recording starts a TLS test server that hands every request it reads to the test, and answers with the handler,
// which reads the body as it came.
func recording(t *testing.T, answer http.HandlerFunc) (*httptest.Server, <-chan received) {
	t.Helper()
	got := make(chan received, 8)
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- received{Header: r.Header.Clone(), Query: r.URL.RawQuery, Body: string(b)}
		r.Body = io.NopCloser(bytes.NewReader(b))
		answer(w, r)
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	return s, got
}

// silent is a handler that answers with its status alone.
func silent(http.ResponseWriter, *http.Request) {}

// intercept is a proxy whose listed host carries the token in the sites, with its host behind it.
type intercept struct {
	proxy     *proxy.Proxy
	up        *upstreams
	roots     *x509.CertPool
	hostRoots *x509.CertPool
	ca        *x509.Certificate
	client    *http.Client
	got       <-chan received
	log       *bytes.Buffer
	file      *bytes.Buffer
	scopes    *scopeNotes
}

// scopeNotes are the scopes the proxy noted, each as the secret's name, the host and the header's value.
type scopeNotes struct {
	mu    sync.Mutex
	notes [][3]string
}

// note takes a secret's scopes as the host named them.
func (n *scopeNotes) note(secret, host, header string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notes = append(n.notes, [3]string{secret, host, header})
}

// taken hands back every note so far.
func (n *scopeNotes) taken() [][3]string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.notes)
}

// intercepting starts a proxy that holds the token for the listed host in the sites, trusting the host's test server,
// and a client in the cage that trusts the proxy's CA.
func intercepting(t *testing.T, value string, sites []string, answer http.HandlerFunc) intercept {
	t.Helper()
	s, got := recording(t, answer)
	return interceptingFor(t, s, got, value, sites)
}

// interceptingFor starts a proxy that holds the token for the listed host in the sites, with the test server as the
// host, and a client in the cage that trusts the proxy's CA.
func interceptingFor(t *testing.T, s *httptest.Server, got <-chan received, value string, sites []string) intercept {
	t.Helper()
	return interceptingAll(t, s, got, proxy.Secret{Name: fixture.Secret, Value: value, Sites: sites})
}

// interceptingAll starts a proxy whose listed host binds the secrets, with the test server as the host, and a client in
// the cage that trusts the proxy's CA.
func interceptingAll(t *testing.T, s *httptest.Server, got <-chan received, secrets ...proxy.Secret) intercept {
	t.Helper()
	return interceptingNow(t, s, got, func() []proxy.Secret { return secrets })
}

// interceptingNow starts a proxy whose listed host binds the secrets the function hands back at each read, with the
// test server as the host, and a client in the cage that trusts the proxy's CA.
func interceptingNow(t *testing.T, s *httptest.Server, got <-chan received, secrets func() []proxy.Secret) intercept {
	t.Helper()
	ca, roots := certtest.CA(t)
	upstreamRoots := x509.NewCertPool()
	upstreamRoots.AddCert(s.Certificate())
	u := newUpstreams()
	u.route(fixture.Port, s)
	var log, file bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&syncWriter{w: &log}, nil))
	rec := audit.New(audit.Options{Log: logger, File: &syncWriter{w: &file}, OCSF: func() bool { return true }})
	scopes := &scopeNotes{}
	p := proxy.New(proxy.Options{
		Scopes:    scopes.note,
		Policy:    (&config.Config{Hosts: []config.Host{listed(fixture.Port)}}).In(config.Run),
		Dial:      u.dial,
		Resolver:  u,
		Log:       logger,
		Audit:     rec.In(config.Run),
		CA:        &ca,
		Roots:     upstreamRoots,
		MarkerKey: fixture.MarkerKey,
		Secrets: func(rule string) []proxy.Secret {
			// Bind the secrets to the listed host alone
			if rule != fixture.Host {
				return nil
			}
			return secrets()
		},
	})
	t.Cleanup(func() { _ = p.Close() })
	c := client(t, p)
	c.Transport.(*http.Transport).TLSClientConfig.RootCAs = roots
	return intercept{proxy: p, up: u, roots: roots, hostRoots: upstreamRoots, ca: ca.Leaf, client: c, got: got, log: &log, file: &file, scopes: scopes}
}

// send makes a request through the proxy and hands back the answer's status, headers and body.
func send(t *testing.T, c *http.Client, method, addr string, header http.Header, body string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, addr, strings.NewReader(body))
	// Stop when the request fails to build
	if err != nil {
		t.Fatalf("Setup: NewRequest(%s) = %v", addr, err)
	}
	maps.Copy(req.Header, header)
	resp, err := c.Do(req)
	// Stop when the request fails
	if err != nil {
		t.Fatalf("%s %s = %v, want an answer", method, addr, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(b)
}

// first hands back the first request the host read, failing the test once the wait runs out.
func first(t *testing.T, got <-chan received) received {
	t.Helper()
	// Wait for the host's record, or give up
	select {
	case r := <-got:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("the host read no request")
		return received{}
	}
}

// hostURL is the listed host's address over TLS, with the path and query.
func hostURL(pathAndQuery string) string {
	return "https://" + fixture.Host + pathAndQuery
}

// The marker in a header reaches the host as the host's own secret.
func TestProxySwapsTheMarkerInAHeader(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)

	_, _, _ = send(t, in.client, http.MethodGet, hostURL("/"), http.Header{"Authorization": {"Bearer " + fixture.SecretMarker}}, "")

	// Require the host to read its secret where the marker was
	if got, want := first(t, in.got).Header.Get("Authorization"), "Bearer "+fixture.TokenValue; got != want {
		t.Errorf("host read Authorization %q, want %q", got, want)
	}
}

// The marker inside a Basic credential reaches the host as the host's own secret, encoded as the host expects.
func TestProxySwapsTheMarkerInsideABasicCredential(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(fixture.Repo+":"+fixture.SecretMarker))

	_, _, _ = send(t, in.client, http.MethodGet, hostURL("/"), http.Header{"Authorization": {basic}}, "")

	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(fixture.Repo+":"+fixture.TokenValue))
	// Require the host to decode its secret where the marker was
	if got := first(t, in.got).Header.Get("Authorization"); got != want {
		t.Errorf("host read Authorization %q, want %q", got, want)
	}
}

// The marker in the query reaches the host as its secret where the host carries it there.
func TestProxySwapsTheMarkerInTheQuery(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Query}, silent)

	_, _, _ = send(t, in.client, http.MethodGet, hostURL("/?key="+fixture.SecretMarker), nil, "")

	// Require the host to read its secret in the query
	if got, want := first(t, in.got).Query, "key="+url.QueryEscape(fixture.TokenValue); got != want {
		t.Errorf("host read query %q, want %q", got, want)
	}
}

// The marker in the body reaches the host as its secret where the host carries it there.
func TestProxySwapsTheMarkerInTheBody(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Body}, silent)

	_, _, _ = send(t, in.client, http.MethodPost, hostURL("/"), nil, "token="+fixture.SecretMarker)

	// Require the host to read its secret in the body
	if got, want := first(t, in.got).Body, "token="+fixture.TokenValue; got != want {
		t.Errorf("host read body %q, want %q", got, want)
	}
}

// A request that carries the secret is recorded by the secret's name and the sites it went to, after the tunnel it
// travels in.
func TestProxyRecordsTheSecretAndItsSites(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header, proxy.Query, proxy.Body}, silent)

	_, _, _ = send(t, in.client, http.MethodPost, hostURL("/v1?key="+fixture.SecretMarker), http.Header{"Authorization": {"Bearer " + fixture.SecretMarker}}, "token="+fixture.SecretMarker)

	_ = first(t, in.got)
	want := []string{
		"NET:OPEN ALLOWED " + fixture.Host + ":443 [rule:" + fixture.Host + " phase:run]",
		"HTTP:POST ALLOWED POST https://" + fixture.Host + "/v1 [rule:" + fixture.Host + " phase:run secret:" + fixture.Secret + " sites:header:authorization,query,body]",
	}
	// Require the tunnel and the request, the secret named by its sites
	if diff := cmp.Diff(want, messages(t, in.log)); diff != "" {
		t.Errorf("log (-want +got):\n%s", diff)
	}
}

// The secret's value stays out of the log and the audit file in every form a request carries it, while both name the
// secret.
func TestProxyKeepsTheSecretValueOutOfItsRecords(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header, proxy.Query, proxy.Body}, silent)
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(fixture.Repo+":"+fixture.SecretMarker))

	_, _, _ = send(t, in.client, http.MethodPost, hostURL("/?key="+fixture.SecretMarker), http.Header{"Authorization": {basic}, "X-Token": {fixture.SecretMarker}}, "token="+fixture.SecretMarker)

	_ = first(t, in.got)
	forms := []string{fixture.TokenValue, url.QueryEscape(fixture.TokenValue), base64.StdEncoding.EncodeToString([]byte(fixture.Repo + ":" + fixture.TokenValue))}
	// Look through both renderings
	for name, records := range map[string]string{"log": in.log.String(), "audit file": in.file.String()} {
		// Require the secret named in each
		if !strings.Contains(records, fixture.Secret) {
			t.Errorf("%s lacks the secret's name:\n%s", name, records)
		}
		// Require every form of the value absent from each
		for _, form := range forms {
			// Report a form of the value that shows
			if strings.Contains(records, form) {
				t.Errorf("%s shows the secret's value as %q:\n%s", name, form, records)
			}
		}
	}
}

// A tunnel to a host with a secret whose address leads inward is recorded once, refused, before the proxy intercepts it.
func TestProxyRefusesAnInwardHostWithASecretOnce(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)
	in.up.resolve(fixture.PrivateAddress)

	status := connectTo(t, in.proxy, fixture.Host)

	want := []string{"NET:REFUSE DENIED " + fixture.Host + ":443 [rule:inward phase:run]"}
	// Require the refusal as the one record
	if diff := cmp.Diff(want, messages(t, in.log)); diff != "" || status != http.StatusForbidden {
		t.Errorf("CONNECT = %d, log (-want +got):\n%s", status, diff)
	}
}

// A request for another host inside a tunnel is recorded as refused, misdirected.
func TestProxyRecordsAMisdirectedRequest(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)
	tlsConn := tunnelTo(t, in)

	_, _ = io.WriteString(tlsConn, "GET / HTTP/1.1\r\nHost: "+fixture.OtherHost+"\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(tlsConn), nil)

	// Stop when the proxy gives no answer
	if err != nil {
		t.Fatalf("read the proxy's answer = %v", err)
	}
	_ = resp.Body.Close()
	want := []string{
		"NET:OPEN ALLOWED " + fixture.Host + ":443 [rule:" + fixture.Host + " phase:run]",
		"HTTP:GET DENIED GET https://" + fixture.OtherHost + "/ [rule:misdirected phase:run]",
	}
	// Require the tunnel and the refusal of the request
	if diff := cmp.Diff(want, messages(t, in.log)); diff != "" {
		t.Errorf("log (-want +got):\n%s", diff)
	}
}

// The marker outside the sites the host carries its secret in stays the marker.
func TestProxyLeavesTheMarkerOutsideTheHostsSites(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)

	_, _, _ = send(t, in.client, http.MethodPost, hostURL("/?key="+fixture.SecretMarker), nil, fixture.SecretMarker)

	got := first(t, in.got)
	want := received{Header: got.Header, Query: "key=" + fixture.SecretMarker, Body: fixture.SecretMarker}
	// Require query and body to keep the marker
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("host read (-want +got):\n%s", diff)
	}
}

// A host free of secrets gets the marker as the cage sent it, through a sealed tunnel.
func TestProxyKeepsTheSecretFromAHostWithoutOne(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)
	other, got := recording(t, silent)
	in.up.routeHost(fixture.Subdomain, fixture.Port, other)
	p := proxy.New(proxy.Options{
		Policy:    (&config.Config{Hosts: []config.Host{listed(fixture.Port), {Name: fixture.Subdomain, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}}}}).In(config.Run),
		Dial:      in.up.dial,
		Resolver:  in.up,
		MarkerKey: fixture.MarkerKey,
		Secrets: func(rule string) []proxy.Secret {
			// Bind the secret to the listed host alone
			if rule != fixture.Host {
				return nil
			}
			return []proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Header}}}
		},
	})
	t.Cleanup(func() { _ = p.Close() })

	_, _, _ = send(t, client(t, p, other), http.MethodGet, "https://"+fixture.Subdomain+"/", http.Header{"Authorization": {"Bearer " + fixture.SecretMarker}}, "")

	// Require the other host to read the marker alone
	if got, want := first(t, got).Header.Get("Authorization"), "Bearer "+fixture.SecretMarker; got != want {
		t.Errorf("other host read Authorization %q, want %q", got, want)
	}
}

// A request inside a host's tunnel that names another host is refused, so a secret stays with its own host when hosts
// share the address.
func TestProxyRefusesAnotherHostInsideATunnel(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)
	tlsConn := tunnelTo(t, in)

	_, _ = io.WriteString(tlsConn, "GET / HTTP/1.1\r\nHost: "+fixture.OtherHost+"\r\nAuthorization: Bearer "+fixture.SecretMarker+"\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(tlsConn), nil)

	// Require an answer from the proxy
	if err != nil {
		t.Fatalf("read the proxy's answer = %v", err)
	}
	_ = resp.Body.Close()
	// Require the request to be called misdirected, and the host's record to stay empty
	if resp.StatusCode != http.StatusMisdirectedRequest || len(in.got) != 0 {
		t.Errorf("request for %s inside %s's tunnel = %d with %d reaching the host, want %d and none",
			fixture.OtherHost, fixture.Host, resp.StatusCode, len(in.got), http.StatusMisdirectedRequest)
	}
}

// A request inside a host's tunnel that names another host is refused with the misdirected verdict.
func TestProxyNamesTheMisdirectedVerdict(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)
	tlsConn := tunnelTo(t, in)

	_, _ = io.WriteString(tlsConn, "GET / HTTP/1.1\r\nHost: "+fixture.OtherHost+"\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(tlsConn), nil)

	// Require an answer from the proxy
	if err != nil {
		t.Fatalf("read the proxy's answer = %v", err)
	}
	defer resp.Body.Close()
	// Require the misdirected verdict
	if got := resp.Header.Get(refusal.Header); got != audit.Misdirected {
		t.Errorf("request for %s inside %s's tunnel names %q, want %q", fixture.OtherHost, fixture.Host, got, audit.Misdirected)
	}
}

// tunnelTo opens a tunnel to the listed host through the proxy and speaks TLS inside it, trusting the proxy's CA.
func tunnelTo(t *testing.T, in intercept) *tls.Conn {
	t.Helper()
	host := fixture.Host
	addr := net.JoinHostPort(host, strconv.Itoa(fixture.Port))
	status, r, c := rawRequest(t, in.proxy, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")
	// Stop when the tunnel stays shut
	if status != http.StatusOK || r.Buffered() != 0 {
		t.Fatalf("Setup: CONNECT %s = %d with %d bytes early, want %d", addr, status, r.Buffered(), http.StatusOK)
	}
	tlsConn := tls.Client(c, &tls.Config{ServerName: host, RootCAs: in.roots, MinVersion: tls.VersionTLS12})
	// Stop when the handshake fails
	if err := tlsConn.HandshakeContext(t.Context()); err != nil {
		t.Fatalf("Setup: TLS handshake with %s = %v", host, err)
	}
	return tlsConn
}

// The secret a host echoes back reaches the cage masked, in headers and body alike.
func TestProxyMasksTheSecretInAResponse(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Echo", fixture.TokenValue)
		_, _ = io.WriteString(w, "token "+fixture.TokenValue)
	})

	_, header, body := send(t, in.client, http.MethodGet, hostURL("/"), nil, "")

	stars := strings.Repeat("*", len(fixture.TokenValue))
	got := []string{header.Get("X-Echo"), body}
	// Require the secret nowhere, and the filler of its length in its place
	if diff := cmp.Diff([]string{stars, "token " + stars}, got); diff != "" {
		t.Errorf("cage read (-want +got):\n%s", diff)
	}
}

// The secret a host echoes inside base64 reaches the cage masked.
func TestProxyMasksTheSecretInsideBase64(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte(fixture.Repo + ":" + fixture.TokenValue))
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, encoded)
	})

	_, _, body := send(t, in.client, http.MethodGet, hostURL("/"), nil, "")

	decoded, _ := base64.StdEncoding.DecodeString(body)
	// Require the decoded body to hold filler where the secret was
	if len(body) != len(encoded) || bytes.Contains(decoded, []byte(fixture.TokenValue)) {
		t.Errorf("cage read %q, decoding to %q, want the secret masked at the same length", body, decoded)
	}
}

// The secret a host sends in pieces reaches the cage masked all the same.
func TestProxyMasksASecretSplitAcrossWrites(t *testing.T) {
	half := len(fixture.TokenValue) / 2
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, func(w http.ResponseWriter, _ *http.Request) {
		rc := http.NewResponseController(w)
		_, _ = io.WriteString(w, fixture.TokenValue[:half])
		_ = rc.Flush()
		time.Sleep(20 * time.Millisecond)
		_, _ = io.WriteString(w, fixture.TokenValue[half:])
	})

	_, _, body := send(t, in.client, http.MethodGet, hostURL("/"), nil, "")

	// Require the whole secret masked
	if want := strings.Repeat("*", len(fixture.TokenValue)); body != want {
		t.Errorf("cage read %q, want %q", body, want)
	}
}

// The secret a host echoes inside a compressed body reaches the cage masked.
func TestProxyMasksTheSecretInACompressedResponse(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		_, _ = io.WriteString(zw, fixture.TokenValue)
		_ = zw.Close()
	})

	_, _, body := send(t, in.client, http.MethodGet, hostURL("/"), nil, "")

	// Require the whole secret masked
	if want := strings.Repeat("*", len(fixture.TokenValue)); body != want {
		t.Errorf("cage read %q, want %q", body, want)
	}
}

// A secret still waiting for its value reaches the host empty, so the marker stays inside the proxy.
func TestProxySendsNothingForASecretWithoutAValue(t *testing.T) {
	in := intercepting(t, "", []string{proxy.Header}, silent)

	_, _, _ = send(t, in.client, http.MethodGet, hostURL("/"), http.Header{"Authorization": {"Bearer " + fixture.SecretMarker}}, "")

	// Require the host to read the scheme alone
	if got := first(t, in.got).Header.Get("Authorization"); got != "Bearer" && got != "Bearer " {
		t.Errorf("host read Authorization %q, want it empty after the scheme", got)
	}
}

// HTTP/2 runs between the cage and the proxy inside a tunnel the proxy opens.
func TestProxySpeaksHTTP2InsideItsTunnel(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, hostURL("/"), nil)

	resp, err := in.client.Do(req)

	// Require an answer
	if err != nil {
		t.Fatalf("GET %s = %v, want an answer", hostURL("/"), err)
	}
	_ = resp.Body.Close()
	// Require the answer to come over HTTP/2
	if resp.ProtoMajor != 2 {
		t.Errorf("GET %s came over %s, want HTTP/2", hostURL("/"), resp.Proto)
	}
}

// The certificate the proxy shows for a host is one strict clients accept: named for the host, for servers alone,
// short-lived, and chained to the CA by its key.
func TestProxyShowsACertificateStrictClientsAccept(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)

	leaf := tunnelTo(t, in).ConnectionState().PeerCertificates[0]

	_, verr := leaf.Verify(x509.VerifyOptions{DNSName: fixture.Host, Roots: in.roots})
	type facts struct {
		Names     []string
		Usage     []x509.ExtKeyUsage
		Short     bool
		Verifies  bool
		OwnKeyIDs bool
	}
	got := facts{
		Names:     leaf.DNSNames,
		Usage:     leaf.ExtKeyUsage,
		Short:     leaf.NotAfter.Sub(leaf.NotBefore) <= strictValidity && leaf.NotBefore.Before(time.Now()),
		Verifies:  verr == nil,
		OwnKeyIDs: bytes.Equal(leaf.AuthorityKeyId, in.ca.SubjectKeyId) && !bytes.Equal(leaf.SubjectKeyId, in.ca.SubjectKeyId),
	}
	want := facts{Names: []string{fixture.Host}, Usage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, Short: true, Verifies: true, OwnKeyIDs: true}
	// Require every trait a strict client checks
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("certificate for %s (-want +got):\n%s", fixture.Host, diff)
	}
}

// A host whose certificate fails the proxy's check is left unreached, and the cage hears 502 Bad Gateway.
func TestProxyRefusesAHostItCannotTrust(t *testing.T) {
	ca, roots := certtest.CA(t)
	s, got := recording(t, silent)
	u := newUpstreams()
	u.route(fixture.Port, s)
	p := proxy.New(proxy.Options{
		Policy:    (&config.Config{Hosts: []config.Host{listed(fixture.Port)}}).In(config.Run),
		Dial:      u.dial,
		Resolver:  u,
		CA:        &ca,
		Roots:     x509.NewCertPool(),
		MarkerKey: fixture.MarkerKey,
		Secrets: func(string) []proxy.Secret {
			return []proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Header}}}
		},
	})
	t.Cleanup(func() { _ = p.Close() })
	c := client(t, p)
	c.Transport.(*http.Transport).TLSClientConfig.RootCAs = roots

	status, _, _ := send(t, c, http.MethodGet, hostURL("/"), http.Header{"Authorization": {"Bearer " + fixture.SecretMarker}}, "")

	// Require 502 Bad Gateway and an empty record at the host
	if status != http.StatusBadGateway || len(got) != 0 {
		t.Errorf("GET %s to an untrusted host = %d with %d reaching it, want %d and none", hostURL("/"), status, len(got), http.StatusBadGateway)
	}
}

// An answer in an encoding beyond the proxy's reach is withheld from the cage, since the secret could hide in it.
func TestProxyWithholdsAnAnswerItCannotRead(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "br")
		_, _ = io.WriteString(w, fixture.TokenValue)
	})

	status, _, body := send(t, in.client, http.MethodGet, hostURL("/"), http.Header{"Accept-Encoding": {"br"}}, "")

	// Require 502 Bad Gateway and a body free of the secret
	if status != http.StatusBadGateway || strings.Contains(body, fixture.TokenValue) {
		t.Errorf("GET %s answered in br = %d %q, want %d without the secret", hostURL("/"), status, body, http.StatusBadGateway)
	}
}

// Each upgrade kubectl exec asks for switches protocols through a host the proxy opens, keeps its version both ways
// and carries bytes both ways, even where the host also speaks HTTP/2, whose streams keep to requests and answers.
func TestProxyCarriesEveryUpgradeKubectlExecAsksForToAHostItOpens(t *testing.T) {
	// Try each upgrade
	for name, u := range upgrades {
		t.Run(name, func(t *testing.T) {
			in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, switching)
			c := tunnelTo(t, in)
			_, _ = io.WriteString(c, u.request("/"))
			r := bufio.NewReader(c)
			resp, err := http.ReadResponse(r, nil)
			// Stop when the answer fails to arrive
			if err != nil {
				t.Fatalf("read the handshake's answer: %v", err)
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

// A secret a host sends inside a binary frame on a channel of kubectl exec reaches the cage masked, the frame as long
// as it was, so its length still holds.
func TestProxyMasksTheSecretInAFrameAndKeepsItsLength(t *testing.T) {
	frame := func(payload string) []byte {
		return append([]byte{0x82, byte(1 + len(payload)), 1}, payload...) //nolint:gosec // the secret stays far below a short frame's limit
	}
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, func(w http.ResponseWriter, _ *http.Request) {
		c, rw, err := http.NewResponseController(w).Hijack()
		// Leave a connection that stays the server's
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		_, _ = rw.Write(frame(fixture.TokenValue))
		_ = rw.Flush()
		_, _ = io.ReadAll(rw)
	})
	c := tunnelTo(t, in)
	_, _ = io.WriteString(c, upgrades["WebSocket"].request("/"))
	r := bufio.NewReader(c)
	resp, err := http.ReadResponse(r, nil)
	// Stop when the answer fails to arrive
	if err != nil {
		t.Fatalf("read the handshake's answer: %v", err)
	}
	defer resp.Body.Close()
	want := frame(strings.Repeat("*", len(fixture.TokenValue)))

	got := make([]byte, len(want))
	_, err = io.ReadFull(r, got)

	// Require the frame whole, its secret masked and its length as sent
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("frame = %v, mismatch (-want +got):\n%s", err, diff)
	}
}

// mutual starts a TLS test server that takes a request only with a client certificate the pool trusts, and hands the
// test the common name of every certificate it took.
func mutual(t *testing.T, clients *x509.CertPool) (*httptest.Server, <-chan received, <-chan string) {
	t.Helper()
	got := make(chan received, 8)
	names := make(chan string, 8)
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		names <- r.TLS.PeerCertificates[0].Subject.CommonName
		got <- received{Header: r.Header.Clone()}
	}))
	s.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: clients, MinVersion: tls.VersionTLS12}
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	return s, got, names
}

// A host that asks for a client certificate gets the one the secret holds with its key, and the request goes through.
func TestProxyShowsTheClientCertificateTheSecretHolds(t *testing.T) {
	id, clients := certtest.CA(t)
	s, got, names := mutual(t, clients)
	in := interceptingFor(t, s, got, string(certtest.PEM(t, id)), []string{proxy.Cert})

	status, _, _ := send(t, in.client, http.MethodGet, hostURL("/"), nil, "")

	// Require the host to answer and to name the certificate it took
	if status != http.StatusOK {
		t.Fatalf("GET %s to a host that asks for a client certificate = %d, want %d", hostURL("/"), status, http.StatusOK)
	}
	// Require the secret's certificate at the host
	if name := <-names; name != id.Leaf.Subject.CommonName {
		t.Errorf("host took the client certificate of %q, want %q", name, id.Leaf.Subject.CommonName)
	}
}

// A secret shown as a client certificate that holds none answers 502 Bad Gateway, and the host reads nothing.
func TestProxyRefusesACertSecretThatHoldsNoCertificate(t *testing.T) {
	_, clients := certtest.CA(t)
	s, got, _ := mutual(t, clients)
	in := interceptingFor(t, s, got, fixture.TokenValue, []string{proxy.Cert})

	status, _, _ := send(t, in.client, http.MethodGet, hostURL("/"), nil, "")

	// Require 502 Bad Gateway and an empty record at the host
	if status != http.StatusBadGateway || len(got) != 0 {
		t.Errorf("GET %s with a secret that holds no certificate = %d with %d reaching the host, want %d and none", hostURL("/"), status, len(got), http.StatusBadGateway)
	}
	// Require the log to name the secret
	if !strings.Contains(in.log.String(), fixture.Secret) {
		t.Errorf("log = %s, want it to name %s", in.log.String(), fixture.Secret)
	}
}

// opening is how a side of a carried tunnel opens: the cage speaking first, the host speaking first, or the host
// speaking first and then ending its side of the stream.
type opening int

const (
	cageFirst opening = iota
	hostFirst
	hostEndsFirst
)

// sshHost is an SSH host that opens with its banner, ends its side there where the opening says so, and hands on the
// first line the client sends.
func sshHost(t *testing.T, how opening) (string, <-chan string) {
	t.Helper()
	ln := listening(t)
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		// Stop when the listener closes first
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.WriteString(c, fixture.SSHBanner)
		// End the host's side where it ends first
		if how == hostEndsFirst {
			_ = c.(*net.TCPConn).CloseWrite()
		}
		line, _ := bufio.NewReader(c).ReadString('\n')
		got <- line
	}()
	return ln.Addr().String(), got
}

// silentHost is a host that says nothing and reports each connection the proxy opens to it, with the count of bytes it
// read there, once the proxy closes it.
func silentHost(t *testing.T) (string, <-chan int64) {
	t.Helper()
	ln := listening(t)
	closed := make(chan int64, 4)
	go func() {
		// Take each connection until the listener closes
		for {
			c, err := ln.Accept()
			// Stop when the listener closes
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				n, _ := io.Copy(io.Discard, c)
				closed <- n
			}()
		}
	}()
	return ln.Addr().String(), closed
}

// listening opens a TCP listener on the loopback for the test.
func listening(t *testing.T) net.Listener {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	// Stop when the host fails to listen
	if err != nil {
		t.Fatalf("Setup: Listen = %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

// guarding starts a proxy whose listed host holds a secret on the other port, reaching hosts through the dial, and
// hands back the roots that trust its CA.
func guarding(t *testing.T, u *upstreams, dial func(context.Context, string, string) (net.Conn, error)) (*proxy.Proxy, *x509.CertPool) {
	t.Helper()
	ca, roots := certtest.CA(t)
	p := proxy.New(proxy.Options{
		Policy:    (&config.Config{Hosts: []config.Host{listed(fixture.OtherPort)}}).In(config.Run),
		Dial:      dial,
		Resolver:  u,
		CA:        &ca,
		MarkerKey: fixture.MarkerKey,
		Secrets: func(string) []proxy.Secret {
			return []proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Header + ":Authorization"}}}
		},
	})
	t.Cleanup(func() { _ = p.Close() })
	return p, roots
}

// reporting dials through the upstreams and reports each host it reached.
func reporting(u *upstreams) (func(context.Context, string, string) (net.Conn, error), <-chan struct{}) {
	reached := make(chan struct{}, 4)
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := u.dial(ctx, network, addr)
		// Report a host the dial reached
		if err == nil {
			reached <- struct{}{}
		}
		return c, err
	}, reached
}

// awaitReach waits until the proxy has reached the host while the cage is silent.
func awaitReach(t *testing.T, reached <-chan struct{}) {
	t.Helper()
	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("the proxy never reached the host, want it reached while the cage is silent")
	}
}

// tunnelOver opens a tunnel through the proxy to the listed host's other port over TCP, whose stream the cage can end
// on its side alone, and hands back the connection with its reader.
func tunnelOver(t *testing.T, p *proxy.Proxy) (*net.TCPConn, *bufio.Reader) {
	t.Helper()
	ln := listening(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, err := ln.Accept()
		// Stop when the listener closes first
		if err != nil {
			return
		}
		defer c.Close()
		p.Handle(ctx, c)
	}()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "tcp", ln.Addr().String())
	// Stop when the cage fails to reach the proxy
	if err != nil {
		t.Fatalf("Setup: Dial = %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = c.Close()
		<-done
	})
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	target := net.JoinHostPort(fixture.Host, strconv.Itoa(fixture.OtherPort))
	_, _ = io.WriteString(c, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\n")
	r := bufio.NewReader(c)
	resp, err := http.ReadResponse(r, nil)
	// Stop when the tunnel stays shut
	if err != nil {
		t.Fatalf("CONNECT %s = %v, want %d", target, err, http.StatusOK)
	}
	_ = resp.Body.Close()
	// Stop when the proxy refuses the tunnel
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT %s = %d, want %d", target, resp.StatusCode, http.StatusOK)
	}
	return c.(*net.TCPConn), r
}

// A port of a host with a secret that carries no TLS passes untouched, whichever side speaks first and whichever ends
// first, as the secret rides in HTTPS alone.
func TestProxyCarriesAPortWithoutTLSUntouchedToAHostWithASecret(t *testing.T) {
	tests := map[string]opening{"client first": cageFirst, "server first": hostFirst, "server ends first": hostEndsFirst}
	// Try each opening
	for name, how := range tests {
		t.Run(name, func(t *testing.T) {
			addr, got := sshHost(t, how)
			u := newUpstreams()
			u.routeTo(fixture.OtherPort, addr)
			p, _ := guarding(t, u, u.dial)
			c, r := tunnelOver(t, p)

			// Speak first where the cage does
			if how == cageFirst {
				_, _ = io.WriteString(c, fixture.SSHBanner)
			}
			banner, err := r.ReadString('\n')
			// Stop when the host's banner arrives altered
			if err != nil || banner != fixture.SSHBanner {
				t.Fatalf("banner the cage read = %q, %v, want %q", banner, err, fixture.SSHBanner)
			}
			// Require the host's end to reach the cage as the end of the stream alone
			if how == hostEndsFirst {
				if rest, err := io.ReadAll(r); err != nil || len(rest) != 0 {
					t.Fatalf("after the banner the cage read %q, %v, want the stream's end", rest, err)
				}
			}
			// Answer the host's banner where the host speaks first
			if how != cageFirst {
				_, _ = io.WriteString(c, fixture.SSHBanner)
			}

			select {
			case line := <-got:
				// Require the host to read the cage's banner as sent
				if line != fixture.SSHBanner {
					t.Errorf("banner the host read = %q, want %q", line, fixture.SSHBanner)
				}
			case <-time.After(5 * time.Second):
				t.Errorf("the host read no banner, want %q", fixture.SSHBanner)
			}
		})
	}
}

// A cage that opens TLS only once the proxy has reached the host still meets the proxy's own certificate, and the
// proxy lets go of the connection it opened to the host.
func TestProxyInterceptsACageThatStartsTLSOnceTheHostIsReached(t *testing.T) {
	addr, closed := silentHost(t)
	u := newUpstreams()
	u.routeTo(fixture.OtherPort, addr)
	dial, reached := reporting(u)
	p, roots := guarding(t, u, dial)
	c, _ := tunnelOver(t, p)
	awaitReach(t, reached)

	err := tls.Client(c, &tls.Config{ServerName: fixture.Host, RootCAs: roots, MinVersion: tls.VersionTLS12}).HandshakeContext(t.Context())

	// Require the handshake with the proxy's own certificate
	if err != nil {
		t.Errorf("TLS handshake after the host is reached = %v, want one with the proxy's certificate", err)
	}
	select {
	case n := <-closed:
		// Require the host to read none of the cage's TLS
		if n != 0 {
			t.Errorf("the host read %d bytes, want none once the cage opens TLS", n)
		}
	case <-time.After(5 * time.Second):
		t.Error("the connection to the host stays open, want it closed once the cage opens TLS")
	}
}

// A cage that opens with TLS meets the proxy's own certificate at once, whether the host fails to answer or answers
// only late, and the proxy gives up the late dial.
func TestProxyInterceptsACageThatOpensWithTLSWhateverTheDialDoes(t *testing.T) {
	tests := map[string]bool{"dial fails": false, "dial hangs": true}
	// Try each way the dial goes
	for name, hangs := range tests {
		t.Run(name, func(t *testing.T) {
			u := newUpstreams()
			u.routeTo(fixture.OtherPort, "")
			ended := make(chan struct{}, 4)
			p, roots := guarding(t, u, func(ctx context.Context, _, addr string) (net.Conn, error) {
				defer func() { ended <- struct{}{} }()
				// Hold the dial until the proxy gives it up where it hangs
				if hangs {
					<-ctx.Done()
				}
				return nil, fmt.Errorf("dial %s: no route to host", addr)
			})
			c, _ := tunnelOver(t, p)

			err := tls.Client(c, &tls.Config{ServerName: fixture.Host, RootCAs: roots, MinVersion: tls.VersionTLS12}).HandshakeContext(t.Context())

			// Require the handshake with the proxy's own certificate
			if err != nil {
				t.Errorf("TLS handshake = %v, want one with the proxy's certificate", err)
			}
			select {
			case <-ended:
			case <-time.After(5 * time.Second):
				t.Error("the dial to the host goes on, want it given up once the cage opens TLS")
			}
		})
	}
}

// A cage that leaves before it sends a byte ends the tunnel, and the proxy closes the connection it opened to the host.
func TestProxyClosesTheHostsConnectionWhenTheCageLeavesSilent(t *testing.T) {
	addr, closed := silentHost(t)
	u := newUpstreams()
	u.routeTo(fixture.OtherPort, addr)
	dial, reached := reporting(u)
	p, _ := guarding(t, u, dial)
	c, _ := tunnelOver(t, p)
	awaitReach(t, reached)

	_ = c.Close()

	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("the connection to the host stays open, want it closed once the cage leaves")
	}
}

// A request inside a tunnel whose entry the allowlist dropped since the tunnel opened is refused with no dial after
// the entry went, as each request inside a tunnel is decided on its own, and the connection the tunnel opened to the
// host closes with nothing carried on it.
func TestProxyRefusesARequestInATunnelWhoseEntryWent(t *testing.T) {
	addr, closed := silentHost(t)
	u := newUpstreams()
	target := net.JoinHostPort(fixture.PrivateAddress, strconv.Itoa(fixture.Port))
	u.routes[target] = addr
	dial, reached := reporting(u)
	ca, roots := certtest.CA(t)
	policy := &changing{}
	policy.to(config.Host{Name: fixture.PrivateAddress, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}})
	p := proxy.New(proxy.Options{
		Policy:    policy,
		Dial:      dial,
		Resolver:  u,
		CA:        &ca,
		MarkerKey: fixture.MarkerKey,
		Secrets: func(string) []proxy.Secret {
			return []proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Header + ":Authorization"}}}
		},
	})
	t.Cleanup(func() { _ = p.Close() })
	status, r, c := rawRequest(t, p, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\n")
	// Stop when the tunnel stays shut
	if status != http.StatusOK || r.Buffered() != 0 {
		t.Fatalf("Setup: CONNECT %s = %d, want %d", target, status, http.StatusOK)
	}
	awaitReach(t, reached)
	tc := tls.Client(c, &tls.Config{ServerName: fixture.PrivateAddress, RootCAs: roots, MinVersion: tls.VersionTLS12})
	// Stop when the handshake fails
	if err := tc.HandshakeContext(t.Context()); err != nil {
		t.Fatalf("Setup: TLS handshake with %s = %v", fixture.PrivateAddress, err)
	}
	policy.to()
	before := len(u.dials())

	_, _ = io.WriteString(tc, "GET / HTTP/1.1\r\nHost: "+fixture.PrivateAddress+"\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(tc), nil)

	// Stop when the tunnel gives no answer
	if err != nil {
		t.Fatalf("GET after the entry went = %v, want an answer", err)
	}
	defer resp.Body.Close()
	// Require a refusal with no dial after the entry went
	if dials := u.dials()[before:]; resp.StatusCode != http.StatusForbidden || len(dials) != 0 {
		t.Errorf("GET after the entry went = %d with dials %v, want %d and none", resp.StatusCode, dials, http.StatusForbidden)
	}
	select {
	case n := <-closed:
		// Require the tunnel's own connection to the host to carry nothing
		if n != 0 {
			t.Errorf("the host read %d bytes on the tunnel's connection, want none", n)
		}
	case <-time.After(5 * time.Second):
		t.Error("the tunnel's connection to the host stays open, want it closed once the cage opens TLS")
	}
}
