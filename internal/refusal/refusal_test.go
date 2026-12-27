package refusal_test

import (
	"bufio"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
)

// pair is the two ends of one TCP connection on the loopback, the client's end first.
func pair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	// Stop when the loopback fails to listen
	if err != nil {
		t.Fatalf("Setup: Listen = %v", err)
	}
	defer l.Close()
	var d net.Dialer
	client, err := d.DialContext(t.Context(), "tcp", l.Addr().String())
	// Stop when the listener stays out of reach
	if err != nil {
		t.Fatalf("Setup: Dial = %v", err)
	}
	server, err := l.Accept()
	// Stop when the connection fails to arrive
	if err != nil {
		t.Fatalf("Setup: Accept = %v", err)
	}
	t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	deadline := time.Now().Add(10 * time.Second)
	_ = client.SetDeadline(deadline)
	_ = server.SetDeadline(deadline)
	return client, server
}

// refused is the refusal of a tunnel to the refused name with the status and the verdict.
func refused(status int, verdict string) *refusal.Error {
	return &refusal.Error{Addr: net.JoinHostPort(fixture.RefusedName, strconv.Itoa(fixture.Port)), Status: status, Verdict: verdict, Reason: fixture.Refusal}
}

// answering answers the server's end of the connection in the protocol given, then closes it.
func answering(server net.Conn, kind refusal.Kind, e *refusal.Error) {
	go func() {
		defer server.Close()
		refusal.Answer(server, kind, e)
	}()
}

// handshake is the error a TLS client meets on the client's end of the connection.
func handshake(t *testing.T, client net.Conn) error {
	t.Helper()
	return tls.Client(client, &tls.Config{ServerName: fixture.RefusedName, MinVersion: tls.VersionTLS12}).HandshakeContext(t.Context())
}

// A flow's opening bytes name its protocol: a ClientHello record names TLS, a method and its space name HTTP, and
// every other opening names neither.
func TestSniffNamesTheProtocolAFlowOpensWith(t *testing.T) {
	cases := map[string]refusal.Kind{
		"\x16\x03\x01\x02\x00\x01": refusal.TLS,
		"\x16\x03\x01\x02\x00\x02": refusal.Other,
		"GET / HTTP/1.1\r\n":       refusal.HTTP,
		"M-SEARCH * HTTP/1.1\r\n":  refusal.HTTP,
		fixture.SSHBanner:          refusal.Other,
		fixture.Message:            refusal.Other,
		"GET":                      refusal.Other,
		"":                         refusal.Other,
	}

	// Check each opening on its own
	for opening, want := range cases {
		got := refusal.Sniff(bufio.NewReader(strings.NewReader(opening)))

		// Report an opening read as another protocol
		if got != want {
			t.Errorf("Sniff(%q) = %v, want %v", opening, got, want)
		}
	}
}

// The proxy's answer reads back as a refusal with its status, verdict and reason.
func TestReadKeepsTheProxysAnswer(t *testing.T) {
	answer := "HTTP/1.1 403 Forbidden\r\n" + refusal.Header + ": " + audit.Unlisted + "\r\nContent-Length: " + strconv.Itoa(len(fixture.Refusal)+1) + "\r\n\r\n" + fixture.Refusal + "\n"
	resp, err := http.ReadResponse(bufio.NewReader(strings.NewReader(answer)), &http.Request{Method: http.MethodConnect})
	// Stop when the answer fails to parse
	if err != nil {
		t.Fatalf("Setup: ReadResponse = %v", err)
	}
	defer resp.Body.Close()

	got := refusal.Read(resp, fixture.RefusedName)

	// Require the answer's parts and a refusal callers recognize
	if got.Status != http.StatusForbidden || got.Verdict != audit.Unlisted || got.Reason != fixture.Refusal || !errors.Is(got, refusal.ErrRefused) || !strings.Contains(got.Error(), fixture.Refusal) {
		t.Errorf("Read = %+v (%v), want 403, unlisted, %q and ErrRefused", got, got, fixture.Refusal)
	}
}

// A TLS client the policy turns away reads the access_denied alert.
func TestAnswerSendsAccessDeniedToARefusedTLSFlow(t *testing.T) {
	client, server := pair(t)
	answering(server, refusal.TLS, refused(http.StatusForbidden, audit.Unlisted))

	err := handshake(t, client)

	// Require the handshake ended by the alert
	if err == nil || !strings.Contains(err.Error(), "tls: access denied") {
		t.Errorf("handshake = %v, want the access_denied alert", err)
	}
}

// A TLS client whose host stays out of reach reads the internal_error alert.
func TestAnswerSendsInternalErrorToAnUnreachedTLSFlow(t *testing.T) {
	client, server := pair(t)
	answering(server, refusal.TLS, refused(http.StatusBadGateway, audit.Unreachable))

	err := handshake(t, client)

	// Require the handshake ended by the alert
	if err == nil || !strings.Contains(err.Error(), "tls: internal error") {
		t.Errorf("handshake = %v, want the internal_error alert", err)
	}
}

// An HTTP client reads the proxy's own answer, with its status, verdict and reason.
func TestAnswerHandsAnHTTPFlowTheProxysAnswer(t *testing.T) {
	client, server := pair(t)
	answering(server, refusal.HTTP, refused(http.StatusForbidden, audit.Unlisted))

	_, _ = io.WriteString(client, "GET / HTTP/1.1\r\nHost: "+fixture.RefusedName+"\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(client), nil)

	// Stop when no answer arrives
	if err != nil {
		t.Fatalf("ReadResponse = %v, want the proxy's answer", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	// Require the status, the verdict and the reason
	if resp.StatusCode != http.StatusForbidden || resp.Header.Get(refusal.Header) != audit.Unlisted || !strings.Contains(string(body), fixture.Refusal) {
		t.Errorf("answer = %d %q %q, want 403, unlisted and %q", resp.StatusCode, resp.Header.Get(refusal.Header), body, fixture.Refusal)
	}
}

// A flow in a protocol the first byte leaves unnamed ends with a reset.
func TestAnswerResetsAFlowInAnotherProtocol(t *testing.T) {
	client, server := pair(t)
	_, _ = io.WriteString(client, fixture.Message)
	answering(server, refusal.Other, refused(http.StatusForbidden, audit.Unlisted))

	_, err := io.ReadAll(client)

	// Require a reset rather than an orderly end
	if err == nil || errors.Is(err, io.EOF) {
		t.Errorf("read after the refusal = %v, want a reset", err)
	}
}
