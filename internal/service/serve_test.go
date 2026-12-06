//go:build unix

package service_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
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
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/service"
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

// socketDir hands a test a short folder for sockets, since a socket's path has to fit the kernel's small limit.
func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "o3s") //nolint:usetesting // t.TempDir's long path outgrows a socket's path limit
	// Stop when the folder fails to appear
	if err != nil {
		t.Fatalf("Setup: MkdirTemp = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// dialEvery is how often a test dials the service again while the service starts to listen.
const dialEvery = 10 * time.Millisecond

// serving runs the service over the home's files until the test ends, the host's traffic landing at the server.
func serving(t *testing.T, h aHome, upstream *httptest.Server) (relay.Unix, *x509.CertPool) {
	t.Helper()
	run, _, roots := servingBoth(t, h, upstream)
	return run, roots
}

// servingBoth runs the service over the home's files for the cage and for the builds, each on sockets of its own,
// until the test ends, the host's traffic landing at the server.
func servingBoth(t *testing.T, h aHome, upstream *httptest.Server) (run, build relay.Unix, roots *x509.CertPool) {
	t.Helper()
	ca, roots := certtest.CA(t)
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	_ = os.WriteFile(caFile, certtest.PEM(t, ca), 0o600)
	upstreamRoots := x509.NewCertPool()
	upstreamRoots.AddCert(upstream.Certificate())
	dir := socketDir(t)
	buildDir := socketDir(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- service.Serve(ctx, service.Options{
			Files:     h.files,
			CA:        caFile,
			Marker:    fixture.Marker,
			Transport: relay.Unix{Dir: dir},
			Build:     relay.Unix{Dir: buildDir},
			Log:       h.logger(),
			Resolver:  resolver{},
			Roots:     upstreamRoots,
			Upstream:  nameservers{},
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, network, upstream.Listener.Addr().String())
			},
		})
	}()
	t.Cleanup(func() {
		cancel()
		// Report a service that fails to stop cleanly
		if err := <-done; err != nil {
			t.Errorf("Serve = %v, want a clean stop", err)
		}
	})
	return relay.Unix{Dir: dir}, relay.Unix{Dir: buildDir}, roots
}

// dialing reaches the service's socket once the service listens on it.
func dialing(t *testing.T, u relay.Unix, s relay.Service) net.Conn {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	// Try again until the service listens or the time runs out
	for {
		c, err := u.Dial(t.Context(), s)
		// Hand back the first connection that gets through
		if err == nil {
			t.Cleanup(func() { _ = c.Close() })
			return c
		}
		// Stop once the service has had time enough to listen
		if time.Now().After(deadline) {
			t.Fatalf("Setup: Dial(%s) = %v", s, err)
		}
		time.Sleep(dialEvery)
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
	req.Header.Set("Authorization", "Bearer "+fixture.Marker)

	resp, err := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Do(req)

	// Require the host to read its own secret
	if err != nil {
		t.Fatalf("GET https://%s = %v, want an answer", fixture.Host, err)
	}
	_ = resp.Body.Close()
	if a := <-got; a != "Bearer "+fixture.TokenValue {
		t.Errorf("host read Authorization %q, want %q", a, "Bearer "+fixture.TokenValue)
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
