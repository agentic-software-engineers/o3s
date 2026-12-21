package proxy_test

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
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

// unknownCA is the record of a client's alert in the clear that it trusts none of the CAs behind a certificate.
var unknownCA = []byte{0x15, 0x03, 0x03, 0x00, 0x02, 0x02, 0x30}

// clearAlerts sends a client's refusal in the clear in place of the sealed record it writes.
type clearAlerts struct{ net.Conn }

// Write passes the handshake through and swaps every sealed record for the alert in the clear.
func (c clearAlerts) Write(b []byte) (int, error) {
	var out []byte
	// Walk the records the client writes at once
	for rest := b; len(rest) >= 5; {
		n := min(5+int(binary.BigEndian.Uint16(rest[3:5])), len(rest))
		// Send the alert in the clear where the client seals a record
		if rest[0] == 0x17 {
			out = append(out, unknownCA...)
		} else {
			out = append(out, rest[:n]...)
		}
		rest = rest[n:]
	}
	_, err := c.Conn.Write(out)
	return len(b), err
}

// handshake opens a tunnel to the listed host from the source, which an empty source leaves out, and speaks TLS inside
// it trusting the roots given. It hands back the certificate the far side shows, or the handshake's failure.
func handshake(t *testing.T, in intercept, source string, roots *x509.CertPool) (*x509.Certificate, error) {
	t.Helper()
	return handshakeOver(t, tunnel(t, in, source), roots)
}

// tunnel opens a tunnel to the listed host from the source, which an empty source leaves out.
func tunnel(t *testing.T, in intercept, source string) net.Conn {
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
	return c
}

// handshakeOver speaks TLS inside the tunnel trusting the roots given. It hands back the certificate the far side shows,
// or the handshake's failure.
func handshakeOver(t *testing.T, c net.Conn, roots *x509.CertPool) (*x509.Certificate, error) {
	t.Helper()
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
	return reachesTheHostOver(t, in, source, func(c net.Conn) net.Conn { return c })
}

// reachesTheHostOver retries the handshake over each tunnel the wrap gives until it shows the host's own certificate, and
// hands back whether it did.
func reachesTheHostOver(t *testing.T, in intercept, source string, wrap func(net.Conn) net.Conn) bool {
	t.Helper()
	// Try until the tunnel reaches the host itself, or give up
	for range 50 {
		// Take the host's own certificate once the tunnel carries it
		if _, err := handshakeOver(t, wrap(tunnel(t, in, source)), in.hostRoots); err == nil {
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

// A source whose client sends its refusal in the clear reaches the host itself on its next tunnel.
func TestProxyTunnelsASourceThatTurnedItsCertificateDownInTheClear(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)

	// Stop when the client takes a certificate it trusts none of the roots for
	if _, err := handshakeOver(t, clearAlerts{tunnel(t, in, aSource)}, x509.NewCertPool()); err == nil {
		t.Fatal("Setup: the handshake with no trusted root succeeded, want it turned down")
	}

	// Require the host's own certificate on a later tunnel from the source
	if !reachesTheHostOver(t, in, aSource, func(c net.Conn) net.Conn { return clearAlerts{c} }) {
		t.Errorf("tunnel from %s after its client turned the certificate down in the clear = intercepted, want the host itself", aSource)
	}
}

// A source whose client completes the handshake and hangs up before it asks for anything, as a client that checks the
// certificate after the handshake does, reaches the host itself on its next tunnel.
func TestProxyTunnelsASourceThatHungUpRightAfterTheHandshake(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)

	hangingUp(t, in, aSource)

	// Require the host's own certificate on a later tunnel from the source, from a client that hangs up the same way
	if !reachesTheHostHangingUp(t, in, aSource) {
		t.Errorf("tunnel from %s after its client hung up right after the handshake = intercepted, want the host itself", aSource)
	}
}

// A source whose client asks for something before it hangs up keeps the proxy's certificate.
func TestProxyKeepsInterceptingASourceThatAsked(t *testing.T) {
	in := intercepting(t, fixture.TokenValue, []string{proxy.Header}, silent)
	tc := tls.Client(tunnel(t, in, aSource), &tls.Config{ServerName: fixture.Host, RootCAs: in.roots, NextProtos: []string{"http/1.1"}})
	// Stop when the request fails to go out
	if _, err := tc.Write([]byte("GET / HTTP/1.1\r\nHost: " + fixture.Host + "\r\n\r\n")); err != nil {
		t.Fatalf("Setup: request = %v", err)
	}
	_, _ = bufio.NewReader(tc).ReadString('\n')
	_ = tc.Close()
	time.Sleep(100 * time.Millisecond)

	cert, err := handshake(t, in, aSource, in.roots)

	// Require the proxy's own certificate on the next tunnel
	if err != nil || cert.Issuer.String() != in.ca.Subject.String() {
		t.Errorf("tunnel from %s after its client asked = %v, %v, want the proxy's certificate", aSource, cert, err)
	}
}

// hangingUp completes a handshake from the source and checks the certificate after it, against the host's own roots,
// hanging up quietly where it fails, and hands back whether the certificate held.
func hangingUp(t *testing.T, in intercept, source string) bool {
	t.Helper()
	tc := tls.Client(tunnel(t, in, source), &tls.Config{ServerName: fixture.Host, InsecureSkipVerify: true}) //nolint:gosec // the client checks the certificate after the handshake, as the one it stands for does
	defer tc.Close()
	// Stop when the handshake fails
	if err := tc.HandshakeContext(t.Context()); err != nil {
		t.Fatalf("Setup: handshake = %v", err)
	}
	certs := tc.ConnectionState().PeerCertificates
	_, err := certs[0].Verify(x509.VerifyOptions{DNSName: fixture.Host, Roots: in.hostRoots})
	return err == nil
}

// reachesTheHostHangingUp retries a client that checks the certificate after the handshake until it holds, and hands
// back whether it did.
func reachesTheHostHangingUp(t *testing.T, in intercept, source string) bool {
	t.Helper()
	// Try until the tunnel reaches the host itself, or give up
	for range 50 {
		// Take the host's own certificate once the tunnel carries it
		if hangingUp(t, in, source) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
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
