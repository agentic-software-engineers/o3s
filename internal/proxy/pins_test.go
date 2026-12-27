package proxy_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
)

// pinning starts a proxy that trusts the roots for the listed host and checks its key against the pins as well, with
// the test server as the host and a client in the cage that trusts the proxy's CA.
func pinning(t *testing.T, s *httptest.Server, roots *x509.CertPool, pins ...[sha256.Size]byte) *http.Client {
	t.Helper()
	ca, cageRoots := certtest.CA(t)
	u := newUpstreams()
	u.route(fixture.Port, s)
	p := proxy.New(proxy.Options{
		Policy:    (&config.Config{Hosts: []config.Host{listed(fixture.Port)}}).In(config.Run),
		Dial:      u.dial,
		Resolver:  u,
		CA:        &ca,
		Roots:     roots,
		MarkerKey: fixture.MarkerKey,
		Secrets: func(string) []proxy.Secret {
			return []proxy.Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{proxy.Header}}}
		},
		Pins: func(rule string) [][sha256.Size]byte {
			// Pin the listed host's key alone
			if rule != fixture.Host {
				return nil
			}
			return pins
		},
	})
	t.Cleanup(func() { _ = p.Close() })
	c := client(t, p)
	c.Transport.(*http.Transport).TLSClientConfig.RootCAs = cageRoots
	return c
}

// trusting is a pool that trusts the test server's own certificate.
func trusting(s *httptest.Server) *x509.CertPool {
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	return roots
}

// keyPin is the pin of a certificate's key.
func keyPin(c *x509.Certificate) [sha256.Size]byte {
	return sha256.Sum256(c.RawSubjectPublicKeyInfo)
}

// signedFor starts a recording TLS test server whose certificate a CA of its own signs for the name until the end,
// and hands back the pool that trusts that CA.
func signedFor(t *testing.T, name string, end time.Time) (*httptest.Server, <-chan received, *x509.CertPool) {
	t.Helper()
	ca, roots := certtest.CA(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	// Stop when the key fails to generate
	if err != nil {
		t.Fatalf("Setup: GenerateKey = %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		DNSNames:     []string{name},
		NotBefore:    end.Add(-time.Hour),
		NotAfter:     end,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Leaf, &key.PublicKey, ca.PrivateKey)
	// Stop when the CA fails to sign
	if err != nil {
		t.Fatalf("Setup: CreateCertificate = %v", err)
	}
	leaf, _ := x509.ParseCertificate(der)
	s, got := recordingWith(t, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf})
	return s, got, roots
}

// recordingWith starts a recording TLS test server that shows the certificate.
func recordingWith(t *testing.T, cert tls.Certificate) (*httptest.Server, <-chan received) {
	t.Helper()
	got := make(chan received, 8)
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got <- received{Header: r.Header.Clone()}
	}))
	s.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	s.StartTLS()
	t.Cleanup(s.Close)
	return s, got
}

// A host the roots trust whose key its pin names takes the secret.
func TestProxyReachesAHostByTheKeyItsPinNames(t *testing.T) {
	s, got := recording(t, silent)
	c := pinning(t, s, trusting(s), keyPin(s.Certificate()))

	status, _, _ := send(t, c, fixture.Method, hostURL(fixture.InsidePath), bearer(), "")

	// Require the host to read its secret
	if read := first(t, got).Header.Get("Authorization"); status != http.StatusOK || read != "Bearer "+fixture.TokenValue {
		t.Errorf("%s %s = %d, host read %q, want %d and the secret", fixture.Method, fixture.InsidePath, status, read, http.StatusOK)
	}
}

// A host whose key its pins leave out is turned away as unpinned, and reads nothing.
func TestProxyTurnsAwayAHostWhoseKeyItsPinsLeaveOut(t *testing.T) {
	s, got := recording(t, silent)
	other, _ := certtest.CA(t)
	c := pinning(t, s, trusting(s), keyPin(other.Leaf))

	status, header, _ := send(t, c, fixture.Method, hostURL(fixture.InsidePath), bearer(), "")

	// Require 502 Bad Gateway naming the pins, and nothing at the host
	if status != http.StatusBadGateway || header.Get(refusal.Header) != audit.Unpinned || len(got) != 0 {
		t.Errorf("%s %s = %d naming %q with %d at the host, want %d naming %s and none", fixture.Method, fixture.InsidePath, status, header.Get(refusal.Header), len(got), http.StatusBadGateway, audit.Unpinned)
	}
}

// A pin adds to the checks of the host's certificate, so a pinned key in a certificate past its end stays out of reach.
func TestProxyTurnsAwayAPinnedKeyInAnEndedCertificate(t *testing.T) {
	s, got, roots := signedFor(t, fixture.Host, time.Now().Add(-time.Hour))
	c := pinning(t, s, roots, keyPin(s.TLS.Certificates[0].Leaf))

	status, _, _ := send(t, c, fixture.Method, hostURL(fixture.InsidePath), bearer(), "")

	// Require 502 Bad Gateway and nothing at the host
	if status != http.StatusBadGateway || len(got) != 0 {
		t.Errorf("%s %s = %d with %d at the host, want %d and none", fixture.Method, fixture.InsidePath, status, len(got), http.StatusBadGateway)
	}
}

// A pin adds to the checks of the host's certificate, so a pinned key in a certificate for another name stays out of
// reach.
func TestProxyTurnsAwayAPinnedKeyInACertificateForAnotherName(t *testing.T) {
	s, got, roots := signedFor(t, fixture.OtherHost, time.Now().Add(time.Hour))
	c := pinning(t, s, roots, keyPin(s.TLS.Certificates[0].Leaf))

	status, _, _ := send(t, c, fixture.Method, hostURL(fixture.InsidePath), bearer(), "")

	// Require 502 Bad Gateway and nothing at the host
	if status != http.StatusBadGateway || len(got) != 0 {
		t.Errorf("%s %s = %d with %d at the host, want %d and none", fixture.Method, fixture.InsidePath, status, len(got), http.StatusBadGateway)
	}
}
