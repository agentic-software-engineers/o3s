//go:build unix

package service_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/service"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/tokenscopes"
)

// resolver answers every name with the fixture's address.
type resolver struct{}

// LookupNetIP answers with the fixture's address.
func (resolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr(fixture.Address)}, nil
}

// nameservers is an empty upstream list.
type nameservers struct{}

// Nameservers hands back an empty list.
func (nameservers) Nameservers() ([]string, error) { return nil, nil }

// switchOCSF turns the setting that writes every decision to the audit file on.
func (h aHome) switchOCSF(t *testing.T) {
	t.Helper()
	c, err := config.Load(filepath.Dir(h.files.Config))
	// Stop when the allowlist fails to read
	if err != nil {
		t.Fatalf("Setup: Load = %v", err)
	}
	c.OCSF = true
	// Stop when the allowlist stays unwritten
	if err := c.Save(filepath.Dir(h.files.Config)); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}
}

// audited reads the audit file's events by their class.
func (h aHome) audited(t *testing.T) []float64 {
	t.Helper()
	h.audit.mu.Lock()
	defer h.audit.mu.Unlock()
	var classes []float64
	// Read the class of every line
	for line := range strings.Lines(h.audit.w.(*bytes.Buffer).String()) {
		var e struct {
			ClassUID float64 `json:"class_uid"`
		}
		// Stop at a line that is no JSON
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("audit line %q: %v", line, err)
		}
		classes = append(classes, e.ClassUID)
	}
	return classes
}

// serving runs the service over the home's files until the test ends, the host's traffic landing at the server.
func serving(t *testing.T, h aHome, upstream *httptest.Server) (relay.Unix, *x509.CertPool) {
	t.Helper()
	run, _, roots := servingBoth(t, h, upstream)
	return run, roots
}

// servingBoth runs the service over the home's files for the cage and for the builds, each on sockets of its own,
// until the test ends, the host's traffic landing at the server. It hands them back once every socket listens.
func servingBoth(t *testing.T, h aHome, upstream *httptest.Server) (run, build relay.Unix, roots *x509.CertPool) {
	t.Helper()
	return servingJobs(t, h, upstream, nil)
}

// servingJobs runs the service as servingBoth does, serving the cage's jobs with the handler the job option makes.
func servingJobs(t *testing.T, h aHome, upstream *httptest.Server, job func(relay.Handler) relay.Handler) (run, build relay.Unix, roots *x509.CertPool) {
	t.Helper()
	ca, roots := certtest.CA(t)
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	_ = os.WriteFile(caFile, certtest.PEM(t, ca), 0o600)
	upstreamRoots := x509.NewCertPool()
	upstreamRoots.AddCert(upstream.Certificate())
	dir := sockettest.Dir(t)
	buildDir := sockettest.Dir(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	listening := make(chan struct{})
	live := service.NewLive(h.files, h.logger())
	rec := audit.New(audit.Options{Log: h.logger(), File: h.audit, OCSF: live.OCSF, Version: fixture.Version})
	go func() {
		done <- service.Serve(ctx, service.Options{
			Live:      live,
			CA:        caFile,
			MarkerKey: fixture.MarkerKey,
			Transport: relay.Unix{Dir: dir},
			Build:     relay.Unix{Dir: buildDir},
			Log:       h.logger(),
			Audit:     rec,
			Agent:     func(_ context.Context, c net.Conn) { _, _ = c.Write([]byte(fixture.Reply)) },
			Resolver:  resolver{},
			Roots:     upstreamRoots,
			Upstream:  nameservers{},
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, network, upstream.Listener.Addr().String())
			},
			Job:       job,
			Listening: func() { close(listening) },
		})
	}()
	t.Cleanup(func() {
		cancel()
		// Report a service that fails to stop cleanly
		if err := <-done; err != nil {
			t.Errorf("Serve = %v, want a clean stop", err)
		}
	})
	// Wait until every socket listens, or stop at a service that ends first
	select {
	case <-listening:
	case err := <-done:
		done <- err
		t.Fatalf("Setup: Serve = %v before every socket listens", err)
	}
	return relay.Unix{Dir: dir}, relay.Unix{Dir: buildDir}, roots
}

// dialing reaches the service's socket, which listens from the start.
func dialing(t *testing.T, u relay.Unix, s relay.Service) net.Conn {
	t.Helper()
	c, err := u.Dial(t.Context(), s)
	// Stop when the service's socket stays shut
	if err != nil {
		t.Fatalf("Setup: Dial(%s) = %v", s, err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// The cage reaches its SSH agent on a socket of its own, and the builds reach none.
func TestServeGivesTheCageItsAgentAlone(t *testing.T) {
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	run, build, _ := servingBoth(t, homeWith(t, nil), upstream)

	got, err := io.ReadAll(dialing(t, run, relay.Agent))
	_, buildErr := build.Dial(t.Context(), relay.Agent)

	// Require the cage's agent to answer and the builds to find none
	if err != nil || string(got) != fixture.Reply || buildErr == nil {
		t.Errorf("cage's agent = %q, %v, builds' agent = %v, want %q and none", got, err, buildErr, fixture.Reply)
	}
}

// The cage's request through the proxy socket reaches its host with the host's secret in place of the marker.
func TestServeSwapsTheSecretForTheCagesRequest(t *testing.T) {
	got := make(chan string, 1)
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got <- r.Header.Get("Authorization")
	}))
	t.Cleanup(upstream.Close)
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret, proxy.Header)}, fixture.Secret+"="+fixture.TokenValue)
	u, roots := serving(t, h, upstream)
	_ = dialing(t, u, relay.Proxy).Close()
	tr := &http.Transport{
		Proxy:           http.ProxyURL(&url.URL{Scheme: "http", Host: "proxy.invalid"}),
		DialContext:     func(ctx context.Context, _, _ string) (net.Conn, error) { return u.Dial(ctx, relay.Proxy) },
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
	}
	t.Cleanup(tr.CloseIdleConnections)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+fixture.Host+"/", nil)
	req.Header.Set("Authorization", "Bearer "+fixture.SecretMarker)

	resp, err := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Do(req)

	// Require an answer
	if err != nil {
		t.Fatalf("GET https://%s = %v, want an answer", fixture.Host, err)
	}
	_ = resp.Body.Close()
	// Require the host to read its own secret
	if a := <-got; a != "Bearer "+fixture.TokenValue {
		t.Errorf("host read Authorization %q, want %q", a, "Bearer "+fixture.TokenValue)
	}
}

// The scopes the host names in its answer to the cage's request with the secret land in the home's record of scopes.
func TestServeNotesTheScopesTheHostNamesForTheSecret(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(tokenscopes.Header, "repo, user")
	}))
	t.Cleanup(upstream.Close)
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret, proxy.Header)}, fixture.Secret+"="+fixture.TokenValue)
	u, roots := serving(t, h, upstream)
	_ = dialing(t, u, relay.Proxy).Close()
	tr := &http.Transport{
		Proxy:           http.ProxyURL(&url.URL{Scheme: "http", Host: "proxy.invalid"}),
		DialContext:     func(ctx context.Context, _, _ string) (net.Conn, error) { return u.Dial(ctx, relay.Proxy) },
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
	}
	t.Cleanup(tr.CloseIdleConnections)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+fixture.Host+"/user", nil)
	req.Header.Set("Authorization", "Bearer "+fixture.SecretMarker)

	resp, err := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Do(req)

	// Require an answer
	if err != nil {
		t.Fatalf("GET https://%s = %v, want an answer", fixture.Host, err)
	}
	_ = resp.Body.Close()
	seen, err := tokenscopes.Read(h.files.Scopes)
	// Require the secret's scopes in the record
	if want := []tokenscopes.Seen{{Secret: fixture.Secret, Host: fixture.Host, Header: "repo, user"}}; err != nil || !cmp.Equal(want, seen, cmpopts.IgnoreFields(tokenscopes.Seen{}, "Since")) {
		t.Errorf("record = %v, %v, want %s with repo, user", seen, err, fixture.Secret)
	}
}

// The cage's lookup of a name the allowlist lacks, through the DNS socket, comes back as missing.
func TestServeAnswersTheCagesLookups(t *testing.T) {
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	h := homeWith(t, []config.Change{open(fixture.Host)})
	u, _ := serving(t, h, upstream)
	c := dialing(t, u, relay.DNS)
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 1, RecursionDesired: true})
	_ = b.StartQuestions()
	_ = b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(fixture.RefusedName + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET})
	msg, _ := b.Finish()

	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(min(len(msg), math.MaxUint16))), msg...))
	var size [2]byte
	_, err := io.ReadFull(c, size[:])
	answer := make([]byte, binary.BigEndian.Uint16(size[:]))
	_, _ = io.ReadFull(c, answer)

	var m dnsmessage.Message
	// Require the refused name answered as missing
	if err != nil || m.Unpack(answer) != nil || m.RCode != dnsmessage.RCodeNameError {
		t.Errorf("lookup of %s = %v, %v, want NXDOMAIN", fixture.RefusedName, m.RCode, err)
	}
}

// connectStatus asks the proxy behind the connection for a tunnel to the host's HTTPS port, and hands back the status
// it answers with.
func connectStatus(t *testing.T, c net.Conn, host string) int {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = fmt.Fprintf(c, "CONNECT %s:%d HTTP/1.1\r\nHost: %s:%d\r\n\r\n", host, fixture.Port, host, fixture.Port)
	resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: http.MethodConnect})
	// Stop when the proxy answers with something other than a response
	if err != nil {
		t.Fatalf("CONNECT %s = %v", host, err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// The cage's jobs socket reaches the job handler, which reaches the cage's own proxy through the handler it is given.
func TestServeHandsTheJobsTheCagesProxy(t *testing.T) {
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	h := homeWith(t, []config.Change{open(fixture.Host)})
	got := make(chan int, 1)
	job := func(proxy relay.Handler) relay.Handler {
		return func(ctx context.Context, c net.Conn) {
			defer c.Close()
			cage, host := net.Pipe()
			go proxy(ctx, host)
			got <- connectStatus(t, cage, fixture.Host)
			_ = cage.Close()
		}
	}
	run, _, _ := servingJobs(t, h, upstream, job)

	_ = dialing(t, run, relay.Job).Close()

	// Require the job handler to reach the listed host through the cage's proxy
	select {
	case status := <-got:
		// Report a tunnel the proxy refused
		if status != http.StatusOK {
			t.Errorf("CONNECT %s through the job's proxy = %d, want %d", fixture.Host, status, http.StatusOK)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("the job socket reached no job handler")
	}
}

// The builds reach the hosts the build needs on their own proxy socket, and the cage reaches the hosts it needs on its
// own, each phase closed to the other's hosts.
func TestServeKeepsTheBuildAndTheCageApart(t *testing.T) {
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	build := open(fixture.OtherHost)
	build.Phase = config.Build
	h := homeWith(t, []config.Change{open(fixture.Host), build})
	run, builds, _ := servingBoth(t, h, upstream)

	got := map[string][2]int{}
	// Ask each phase's proxy for each host
	for _, host := range []string{fixture.Host, fixture.OtherHost} {
		got[host] = [2]int{connectStatus(t, dialing(t, builds, relay.BuildProxy), host), connectStatus(t, dialing(t, run, relay.Proxy), host)}
	}

	want := map[string][2]int{fixture.Host: {http.StatusForbidden, http.StatusOK}, fixture.OtherHost: {http.StatusOK, http.StatusForbidden}}
	// Require each host open in its own phase alone
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("CONNECT status through the build and the cage (-want +got):\n%s", diff)
	}
}

// The service writes its start and every decision to the audit file while the home's settings ask for it.
func TestServeWritesTheAuditFileWhileTheSettingIsOn(t *testing.T) {
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	h := homeWith(t, []config.Change{open(fixture.Host)})
	h.switchOCSF(t)
	run, _ := serving(t, h, upstream)

	_ = connectStatus(t, dialing(t, run, relay.Proxy), fixture.Host)

	// Require the start and the tunnel in the audit file
	if diff := cmp.Diff([]float64{6002, 4001}, h.audited(t)); diff != "" {
		t.Errorf("audit file classes (-want +got):\n%s", diff)
	}
}

// The audit file stays empty while the home's settings leave it off, and the log still takes every decision.
func TestServeLeavesTheAuditFileWhileTheSettingIsOff(t *testing.T) {
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	h := homeWith(t, []config.Change{open(fixture.Host)})
	run, _ := serving(t, h, upstream)

	_ = connectStatus(t, dialing(t, run, relay.Proxy), fixture.Host)

	// Require an empty audit file and the tunnel's line in the log
	if got := h.audited(t); len(got) != 0 || !strings.Contains(h.log.String(), "NET:OPEN ALLOWED "+fixture.Host) {
		t.Errorf("audit file classes = %v, log:\n%s\nwant no event and the tunnel's line", got, h.log.String())
	}
}

// cageClient is the cage's HTTP client, which reaches every host through the proxy socket and trusts the proxy's CA.
func cageClient(t *testing.T, u relay.Unix, roots *x509.CertPool) *http.Client {
	t.Helper()
	tr := &http.Transport{
		Proxy:           http.ProxyURL(&url.URL{Scheme: "http", Host: "proxy.invalid"}),
		DialContext:     func(ctx context.Context, _, _ string) (net.Conn, error) { return u.Dial(ctx, relay.Proxy) },
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
	}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 5 * time.Second}
}

// The token endpoint's answer to a sign-in reaches the cage with stand-ins, while the real tokens go to the grants
// file in the home's state, which the owner alone reads.
func TestServeKeepsASignInsTokensInTheGrantsFile(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"`+fixture.SignedToken+`","refresh_token":"`+fixture.PrefixedToken+`","expires_in":3600}`)
	}))
	t.Cleanup(upstream.Close)
	h := homeWith(t, nil)
	h.signIns(t, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint, NeededBy: []string{"user"}})
	u, roots := serving(t, h, upstream)
	form := url.Values{"grant_type": {"authorization_code"}, "code": {"code"}, "client_id": {fixture.Feature}}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, fixture.TokenEndpoint, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := cageClient(t, u, roots).Do(req)

	// Require an answer
	if err != nil {
		t.Fatalf("POST = %v, want an answer", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	kept, _ := os.ReadFile(h.files.Grants)
	info, err := os.Stat(h.files.Grants)
	// Require stand-ins in the cage, and the real token in the owner's grants file
	if err != nil || strings.Contains(string(body), fixture.SignedToken) || !strings.Contains(string(kept), fixture.SignedToken) || info.Mode().Perm() != 0o600 {
		t.Errorf("cage read %d %s, grants file %v holds the token: %v", resp.StatusCode, body, info, strings.Contains(string(kept), fixture.SignedToken))
	}
}

// Each switch of a sign-in's passthrough in the settings lands in the audit file once the proxy next looks at the
// sign-ins.
func TestServeRecordsEachSwitchOfPassthrough(t *testing.T) {
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	h := homeWith(t, []config.Change{open(fixture.Host)})
	h.switchOCSF(t)
	h.signIns(t, signIn(fixture.SignIn, true, false))
	run, _ := serving(t, h, upstream)
	_ = connectStatus(t, dialing(t, run, relay.Proxy), fixture.Host)

	h.signIns(t, signIn(fixture.SignIn, true, true))
	_ = connectStatus(t, dialing(t, run, relay.Proxy), fixture.Host)

	// Require the start, a tunnel, the switch and the next tunnel
	if diff := cmp.Diff([]float64{6002, 4001, 6002, 4001}, h.audited(t)); diff != "" {
		t.Errorf("audit file classes (-want +got):\n%s", diff)
	}
}

// A grants file that fails to read stops the service before it serves, naming the file, so no sign-in's endpoint
// opens without a keep for its tokens.
func TestServeRefusesToStartOnUnreadableGrants(t *testing.T) {
	h := homeWith(t, []config.Change{open(fixture.Host)})
	h.signIns(t, signIn(fixture.SignIn, true, false))
	_ = os.MkdirAll(filepath.Dir(h.files.Grants), 0o700)
	_ = os.WriteFile(h.files.Grants, []byte(`{"grants": [`), 0o600)
	live := service.NewLive(h.files, h.logger())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	err := service.Serve(ctx, service.Options{
		Live:      live,
		Transport: relay.Unix{Dir: sockettest.Dir(t)},
		Log:       h.logger(),
		Audit:     audit.New(audit.Options{Log: h.logger(), File: h.audit, OCSF: live.OCSF, Version: fixture.Version}),
		Listening: func() { t.Error("the service listens on unreadable grants") },
	})

	// Require the service stopped, naming the grants file
	if err == nil || !strings.Contains(err.Error(), h.files.Grants) {
		t.Errorf("Serve() = %v, want a failure naming %s", err, h.files.Grants)
	}
}

// A sign-in whose tokens pass through from the start lands in the audit file right after the service's start.
func TestServeRecordsASignInPassingThroughFromTheStart(t *testing.T) {
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	h := homeWith(t, []config.Change{open(fixture.Host)})
	h.switchOCSF(t)
	h.signIns(t, signIn(fixture.SignIn, true, true))
	run, _ := serving(t, h, upstream)

	_ = connectStatus(t, dialing(t, run, relay.Proxy), fixture.Host)

	// Require the start, the sign-in passing through, and the tunnel
	if diff := cmp.Diff([]float64{6002, 6002, 4001}, h.audited(t)); diff != "" {
		t.Errorf("audit file classes (-want +got):\n%s", diff)
	}
}

// A switch of passthrough lands in the audit file once the service next reads the settings, whichever lookup reads
// them.
func TestServeRecordsASwitchOfPassthroughOnAnyLookup(t *testing.T) {
	upstream := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	build := open(fixture.OtherHost)
	build.Phase = config.Build
	h := homeWith(t, []config.Change{open(fixture.Host), build})
	h.switchOCSF(t)
	h.signIns(t, signIn(fixture.SignIn, true, false))
	_, builds, _ := servingBoth(t, h, upstream)

	h.signIns(t, signIn(fixture.SignIn, true, true))
	_ = connectStatus(t, dialing(t, builds, relay.BuildProxy), fixture.OtherHost)

	// Require the start, the switch, and the build's tunnel
	if diff := cmp.Diff([]float64{6002, 6002, 4001}, h.audited(t)); diff != "" {
		t.Errorf("audit file classes (-want +got):\n%s", diff)
	}
}

// Neither the log nor the audit file holds a sign-in's real token after a grant and a refresh, while the swap is on
// record.
func TestServeKeepsASignInsTokensOutOfTheRecords(t *testing.T) {
	var refreshes atomic.Int32
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Answer the token endpoint alone, every other path with its status
		if r.URL.Path != fixture.EndpointPath {
			return
		}
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		// Answer a refresh with new tokens, and a code with tokens due at once
		if r.PostForm.Get("grant_type") == "refresh_token" {
			refreshes.Add(1)
			_, _ = io.WriteString(w, `{"access_token":"`+fixture.ExchangedToken+`","refresh_token":"`+fixture.RefreshToken+`","expires_in":3600}`)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"`+fixture.SignedToken+`","refresh_token":"`+fixture.PrefixedToken+`","expires_in":60}`)
	}))
	t.Cleanup(upstream.Close)
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.SignIn, config.HeaderSite)})
	h.switchOCSF(t)
	h.signIns(t, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint, NeededBy: []string{"user"}})
	u, roots := serving(t, h, upstream)
	c := cageClient(t, u, roots)
	form := url.Values{"grant_type": {"authorization_code"}, "code": {"code"}, "client_id": {fixture.Feature}}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, fixture.TokenEndpoint, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.Do(req)
	// Stop when the sign-in gets no answer
	if err != nil {
		t.Fatalf("Setup: sign-in = %v", err)
	}
	var answer struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&answer)
	_ = resp.Body.Close()
	api, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+fixture.Host+"/", nil)
	api.Header.Set("Authorization", "Bearer "+answer.AccessToken)

	resp, err = c.Do(api)

	// Stop when the request gets no answer
	if err != nil {
		t.Fatalf("GET = %v", err)
	}
	_ = resp.Body.Close()
	h.audit.mu.Lock()
	records := h.log.String() + h.audit.w.(*bytes.Buffer).String()
	h.audit.mu.Unlock()
	// Require the refresh made, the sign-in on record, and no real token anywhere
	if refreshes.Load() != 1 || !strings.Contains(records, fixture.SignIn) || strings.Contains(records, fixture.SignedToken) ||
		strings.Contains(records, fixture.PrefixedToken) || strings.Contains(records, fixture.ExchangedToken) || strings.Contains(records, fixture.RefreshToken) {
		t.Errorf("%d refreshes, records:\n%s", refreshes.Load(), records)
	}
}

// authorizationThrough sends a request with the secret's marker to the host through a proxy socket, and hands back the
// Authorization header the host read, empty where the request never reached it.
func authorizationThrough(t *testing.T, u relay.Unix, s relay.Service, roots *x509.CertPool, read <-chan string) string {
	t.Helper()
	tr := &http.Transport{
		Proxy:           http.ProxyURL(&url.URL{Scheme: "http", Host: "proxy.invalid"}),
		DialContext:     func(ctx context.Context, _, _ string) (net.Conn, error) { return u.Dial(ctx, s) },
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
	}
	t.Cleanup(tr.CloseIdleConnections)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+fixture.Host+"/", nil)
	req.Header.Set("Authorization", "Bearer "+fixture.SecretMarker)
	resp, err := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Do(req)
	// Read an answer the proxy or the host gave
	if err == nil {
		_ = resp.Body.Close()
	}
	// Hand back what the host read, or nothing where the request stopped short of it
	select {
	case a := <-read:
		return a
	default:
		return ""
	}
}

// readingAuthorization is a host that passes the Authorization header of every request it reads to the channel.
func readingAuthorization(t *testing.T) (*httptest.Server, <-chan string) {
	t.Helper()
	read := make(chan string, 4)
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		read <- r.Header.Get("Authorization")
	}))
	t.Cleanup(upstream.Close)
	return upstream, read
}

// A host the build needs without a secret and the cage needs with one keeps the secret out of the build's requests,
// while the cage's requests carry it.
func TestServeKeepsARunSecretOutOfTheBuild(t *testing.T) {
	upstream, read := readingAuthorization(t)
	build := open(fixture.Host)
	build.Phase = config.Build
	h := homeWith(t, []config.Change{build, carrying(fixture.Host, fixture.Secret, proxy.Header)}, fixture.Secret+"="+fixture.TokenValue)
	run, builds, roots := servingBoth(t, h, upstream)

	got := [2]bool{
		authorizationThrough(t, builds, relay.BuildProxy, roots, read) == "Bearer "+fixture.TokenValue,
		authorizationThrough(t, run, relay.Proxy, roots, read) == "Bearer "+fixture.TokenValue,
	}

	// Require the secret in the cage's request alone
	if got != [2]bool{false, true} {
		t.Errorf("secret reached the host through the build, the cage = %v, want false, true", got)
	}
}

// A secret bound for the build reaches the host in the build's requests.
func TestServeSwapsABuildSecretForTheBuildsRequest(t *testing.T) {
	upstream, read := readingAuthorization(t)
	build := carrying(fixture.Host, fixture.Secret, proxy.Header)
	build.Phase = config.Build
	h := homeWith(t, []config.Change{build}, fixture.Secret+"="+fixture.TokenValue)
	_, builds, roots := servingBoth(t, h, upstream)

	got := authorizationThrough(t, builds, relay.BuildProxy, roots, read)

	// Require the host to read its own secret
	if got != "Bearer "+fixture.TokenValue {
		t.Errorf("host read Authorization %q through the build, want %q", got, "Bearer "+fixture.TokenValue)
	}
}
