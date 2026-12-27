package proxy_test

import (
	"crypto/sha256"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// pinning starts a proxy that trusts no CA for the listed host and checks its key by the pins alone, with the test
// server as the host and a client in the cage that trusts the proxy's CA.
func pinning(t *testing.T, s *httptest.Server, pins ...[sha256.Size]byte) *http.Client {
	t.Helper()
	ca, roots := certtest.CA(t)
	u := newUpstreams()
	u.route(fixture.Port, s)
	p := proxy.New(proxy.Options{
		Policy:   (&config.Config{Hosts: []config.Host{listed(fixture.Port)}}).In(config.Run),
		Dial:     u.dial,
		Resolver: u,
		CA:       &ca,
		Roots:    x509.NewCertPool(),
		Marker:   fixture.Marker,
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
	c.Transport.(*http.Transport).TLSClientConfig.RootCAs = roots
	return c
}

// keyPin is the pin of a certificate's key.
func keyPin(c *x509.Certificate) [sha256.Size]byte {
	return sha256.Sum256(c.RawSubjectPublicKeyInfo)
}

// A host whose key its pin names takes the secret, though no CA the proxy trusts signed its certificate.
func TestProxyReachesAHostByTheKeyItsPinNames(t *testing.T) {
	s, got := recording(t, silent)
	c := pinning(t, s, keyPin(s.Certificate()))

	status, _, _ := send(t, c, fixture.Method, hostURL(fixture.InsidePath), bearer(), "")

	// Require the host to read its secret
	if read := first(t, got).Header.Get("Authorization"); status != http.StatusOK || read != "Bearer "+fixture.TokenValue {
		t.Errorf("%s %s = %d, host read %q, want %d and the secret", fixture.Method, fixture.InsidePath, status, read, http.StatusOK)
	}
}

// A host whose key its pins leave out stays out of reach, and reads nothing.
func TestProxyTurnsAwayAHostWhoseKeyItsPinsLeaveOut(t *testing.T) {
	s, got := recording(t, silent)
	other, _ := certtest.CA(t)
	c := pinning(t, s, keyPin(other.Leaf))

	status, _, _ := send(t, c, fixture.Method, hostURL(fixture.InsidePath), bearer(), "")

	// Require 502 Bad Gateway and nothing at the host
	if status != http.StatusBadGateway || len(got) != 0 {
		t.Errorf("%s %s = %d with %d at the host, want %d and none", fixture.Method, fixture.InsidePath, status, len(got), http.StatusBadGateway)
	}
}
