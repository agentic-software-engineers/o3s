package proxy_test

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// Sources of tunnels the tests open from inside the cage.
const (
	aSource     = fixture.Source
	otherSource = fixture.OtherSource
)

// handshake opens a tunnel to the listed host from the source, which an empty source leaves out, and speaks TLS inside
// it trusting the roots given. It hands back the certificate the far side shows, or the handshake's failure.
func handshake(t *testing.T, in intercept, source string, roots *x509.CertPool) (*x509.Certificate, error) {
	t.Helper()
	addr := net.JoinHostPort(fixture.Host, strconv.Itoa(fixture.Port))
	request := "CONNECT " + addr + " HTTP/1.1\r\nHost: " + addr + "\r\n"
	// Name the source where the tunnel carries one
	if source != "" {
		request += relay.SourceHeader + ": " + source + "\r\n"
	}
	status, _, c := rawRequest(t, in.proxy, request+"\r\n")
	// Stop when the tunnel stays shut
	if status != http.StatusOK {
		t.Fatalf("Setup: CONNECT %s = %d, want %d", addr, status, http.StatusOK)
	}
	tc := tls.Client(c, &tls.Config{ServerName: fixture.Host, RootCAs: roots, MinVersion: tls.VersionTLS12})
	defer tc.Close()
	// Hand back a handshake the client turns down
	if err := tc.HandshakeContext(t.Context()); err != nil {
		return nil, err
	}
	return tc.ConnectionState().PeerCertificates[0], nil
}

// rejecting turns down the proxy's certificate for the host from the source, as a client that trusts other CAs does.
func rejecting(t *testing.T, in intercept, source string) {
	t.Helper()
	// Stop when the client takes a certificate it trusts none of the roots for
	if _, err := handshake(t, in, source, x509.NewCertPool()); err == nil {
		t.Fatal("Setup: the handshake with no trusted root succeeded, want it turned down")
	}
}

// reachesTheHost retries the handshake until it shows the host's own certificate, since the proxy learns once it reads the
// client's alert, and hands back whether it did.
func reachesTheHost(t *testing.T, in intercept, source string) bool {
	t.Helper()
	// Try until the tunnel reaches the host itself, or give up
	for range 50 {
		// Take the host's own certificate once the tunnel carries it
		if _, err := handshake(t, in, source, in.hostRoots); err == nil {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// A source whose client turns the proxy's certificate down reaches the host itself on its next tunnel, untouched.
func TestProxyTunnelsASourceThatTurnedItsCertificateDown(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)
	rejecting(t, in, aSource)

	// Require the host's own certificate on a later tunnel from the source
	if !reachesTheHost(t, in, aSource) {
		t.Errorf("tunnel from %s after its client turned the certificate down = intercepted, want the host itself", aSource)
	}
}

// Another source keeps the proxy's certificate and its secret after one source turned the certificate down.
func TestProxyKeepsInterceptingOtherSources(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)
	rejecting(t, in, aSource)
	reachesTheHost(t, in, aSource)

	cert, err := handshake(t, in, otherSource, in.roots)

	// Require the proxy's own certificate for the other source
	if err != nil || cert.Issuer.String() != in.ca.Subject.String() {
		t.Errorf("tunnel from %s = %v, %v, want the proxy's certificate", otherSource, cert, err)
	}
}

// A tunnel that names no source keeps the proxy's certificate whatever its client turned down before.
func TestProxyKeepsInterceptingTheCagesOwnTools(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)
	rejecting(t, in, "")
	time.Sleep(100 * time.Millisecond)

	cert, err := handshake(t, in, "", in.roots)

	// Require the proxy's own certificate for a tunnel without a source
	if err != nil || cert.Issuer.String() != in.ca.Subject.String() {
		t.Errorf("tunnel without a source = %v, %v, want the proxy's certificate", cert, err)
	}
}
