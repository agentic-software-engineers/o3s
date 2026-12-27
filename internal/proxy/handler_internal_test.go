package proxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
)

// waitFor bounds how long a test waits for a tunnel to reach its handler.
const waitFor = 5 * time.Second

// scripted is a handler that hands each tunnel to the test's script and keeps every refusal it answers.
type scripted struct {
	protocol string
	script   func(ctx context.Context, t *Tunnel) error
	served   chan *Tunnel
	refused  chan *refusal.Error
}

// newScripted makes a handler of the login protocol that runs the script on every tunnel.
func newScripted(script func(ctx context.Context, t *Tunnel) error) *scripted {
	return &scripted{protocol: fixture.LoginProtocol, script: script, served: make(chan *Tunnel, 1), refused: make(chan *refusal.Error, 1)}
}

// Protocol names the protocol the handler serves.
func (s *scripted) Protocol() string { return s.protocol }

// Serve hands the tunnel to the test and runs the script on it.
func (s *scripted) Serve(ctx context.Context, t *Tunnel) error {
	s.served <- t
	return s.script(ctx, t)
}

// Refuse keeps the refusal for the test.
func (s *scripted) Refuse(_ net.Conn, e *refusal.Error) { s.refused <- e }

// idle is a script that leaves the tunnel as it stands.
func idle(context.Context, *Tunnel) error { return nil }

// outwardResolver answers every name with one address outside the private networks.
type outwardResolver struct{}

// LookupNetIP answers with the outward address.
func (outwardResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr(fixture.Address)}, nil
}

// handling starts a proxy whose listed host binds the secrets, with the handler beside its own, and hands back the
// pool that trusts the proxy's CA.
func handling(t *testing.T, h Handler, secs ...Secret) (*Proxy, *x509.CertPool) {
	t.Helper()
	ca, roots := certtest.CA(t)
	host := config.Host{Name: fixture.Host, Ports: []int{fixture.Port, fixture.OtherPort}, NeededBy: config.NeededBy{Run: []string{"user"}}}
	p := New(Options{
		Policy:   (&config.Config{Hosts: []config.Host{host}}).In(config.Run),
		Resolver: outwardResolver{},
		CA:       &ca,
		Marker:   fixture.Marker,
		Secrets:  func(string) []Secret { return secs },
	})
	t.Cleanup(func() { _ = p.Close() })
	p.handlers[h.Protocol()] = h
	return p, roots
}

// opened is the cage's side of a tunnel the proxy opened, whose reads come first from what the reader holds.
type opened struct {
	net.Conn
	r *bufio.Reader
}

// Read reads what the reader holds first, then the connection.
func (o opened) Read(b []byte) (int, error) { return o.r.Read(b) }

// open asks the proxy for a tunnel to the listed host on the port, and hands back the cage's side once it opens.
func open(t *testing.T, p *Proxy, port int) net.Conn {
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
	_ = cage.SetDeadline(time.Now().Add(waitFor))
	addr := net.JoinHostPort(fixture.Host, strconv.Itoa(port))
	// Stop when the request fails to go out
	if _, err := io.WriteString(cage, "CONNECT "+addr+" HTTP/1.1\r\nHost: "+addr+"\r\n\r\n"); err != nil {
		t.Fatalf("Setup: CONNECT %s = %v", addr, err)
	}
	r := bufio.NewReader(cage)
	resp, err := http.ReadResponse(r, &http.Request{Method: http.MethodConnect})
	// Stop when the tunnel stays shut
	if err != nil {
		t.Fatalf("Setup: CONNECT %s = %v, want 200", addr, err)
	}
	_ = resp.Body.Close()
	// Stop when the proxy answers with anything but an open tunnel
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Setup: CONNECT %s = %s, want 200", addr, resp.Status)
	}
	_ = cage.SetDeadline(time.Time{})
	return opened{Conn: cage, r: r}
}

// servedBy waits for the tunnel the handler serves, failing the test once the wait runs out.
func servedBy(t *testing.T, s *scripted) *Tunnel {
	t.Helper()
	// Wait for the tunnel, or give up
	select {
	case tun := <-s.served:
		return tun
	case <-time.After(waitFor):
		t.Fatalf("no tunnel reached the %s handler", s.protocol)
		return nil
	}
}

// loginSecret is a secret the login protocol carries on the port.
func loginSecret(port int) Secret {
	return Secret{Name: fixture.Secret, Value: fixture.TokenValue, Protocol: fixture.LoginProtocol, Ports: []int{port}}
}

// A tunnel to a port a binding of another protocol takes reaches that protocol's handler, naming its host and port.
func TestInterceptHandsATunnelToItsBindingsProtocol(t *testing.T) {
	s := newScripted(idle)
	p, _ := handling(t, s, loginSecret(fixture.Port))

	open(t, p, fixture.Port)

	tun := servedBy(t, s)
	// Require the host and port the tunnel asked for
	if tun.Host() != fixture.Host || tun.Port() != fixture.Port {
		t.Errorf("tunnel = %s:%d, want %s:%d", tun.Host(), tun.Port(), fixture.Host, fixture.Port)
	}
}

// A binding that names no protocol keeps its host's tunnels with HTTPS.
func TestHandlerForTakesHTTPSWhereTheBindingNamesNoProtocol(t *testing.T) {
	p, _ := handling(t, newScripted(idle))

	h := p.handlerFor(tunnelTo{host: fixture.Host, port: fixture.Port}, []Secret{{Name: fixture.Secret, Value: fixture.TokenValue, Sites: []string{Header}}})

	// Require the HTTPS handler
	if h.Protocol() != HTTPS {
		t.Errorf("handlerFor = %s, want %s", h.Protocol(), HTTPS)
	}
}

// A port no binding of another protocol takes stays with HTTPS, as every port of a host with a secret does today.
func TestHandlerForKeepsHTTPSOnAPortNoOtherProtocolTakes(t *testing.T) {
	p, _ := handling(t, newScripted(idle))

	h := p.handlerFor(tunnelTo{host: fixture.Host, port: fixture.Port}, []Secret{loginSecret(fixture.OtherPort)})

	// Require the HTTPS handler
	if h.Protocol() != HTTPS {
		t.Errorf("handlerFor = %s, want %s", h.Protocol(), HTTPS)
	}
}

// A refusal the handler hands back reaches the cage in the handler's own protocol.
func TestInterceptAnswersAHandlersRefusalInItsProtocol(t *testing.T) {
	want := &refusal.Error{Status: http.StatusForbidden, Verdict: ruleName(fixture.Secret, "ports")}
	s := newScripted(func(context.Context, *Tunnel) error { return want })
	p, _ := handling(t, s, loginSecret(fixture.Port))

	open(t, p, fixture.Port)

	// Require the handler to answer the refusal it handed back
	select {
	case got := <-s.refused:
		if got != want {
			t.Errorf("Refuse(%+v), want %+v", got, want)
		}
	case <-time.After(waitFor):
		t.Error("the handler answered no refusal")
	}
}

// A tunnel ends the cage's TLS with a certificate for its host, which the cage's trust in the proxy's CA takes.
func TestTunnelEndsTheCagesTLSWithTheHostsCertificate(t *testing.T) {
	s := newScripted(func(ctx context.Context, t *Tunnel) error {
		// Greet the cage once its TLS is over
		if err := t.StartTLS(ctx); err != nil {
			return err
		}
		_, err := io.WriteString(t.Conn(), fixture.Reply)
		return err
	})
	p, roots := handling(t, s, loginSecret(fixture.Port))
	cage := tls.Client(open(t, p, fixture.Port), &tls.Config{RootCAs: roots, ServerName: fixture.Host, MinVersion: tls.VersionTLS12})
	_ = cage.SetDeadline(time.Now().Add(waitFor))

	got, err := io.ReadAll(io.LimitReader(cage, int64(len(fixture.Reply))))

	// Require the greeting over TLS the cage trusts
	if err != nil || string(got) != fixture.Reply {
		t.Errorf("read over TLS = %q, %v, want %q", got, err, fixture.Reply)
	}
}

// swapping opens a tunnel to the port whose handler swaps the field and hands back what it made of it.
func swapping(t *testing.T, port int, field string, secs ...Secret) (string, string, error) {
	t.Helper()
	type swapped struct {
		field, secret string
		err           error
	}
	out := make(chan swapped, 1)
	s := newScripted(func(_ context.Context, t *Tunnel) error {
		b, secret, err := t.Swap([]byte(field))
		out <- swapped{string(b), secret, err}
		return nil
	})
	p, _ := handling(t, s, secs...)
	open(t, p, port)
	// Wait for the swap, or give up
	select {
	case got := <-out:
		return got.field, got.secret, got.err
	case <-time.After(waitFor):
		t.Fatal("the handler swapped nothing")
		return "", "", nil
	}
}

// The marker in a login field becomes the secret its binding holds, naming the secret.
func TestTunnelSwapsTheMarkerInALoginField(t *testing.T) {
	got, secret, err := swapping(t, fixture.Port, fixture.Marker, loginSecret(fixture.Port))

	// Require the secret in the marker's place
	if err != nil || got != fixture.TokenValue || secret != fixture.Secret {
		t.Errorf("Swap = %q for %q, %v, want %q for %q", got, secret, err, fixture.TokenValue, fixture.Secret)
	}
}

// A login field without the marker stays as sent, carrying no secret.
func TestTunnelLeavesAFieldWithoutTheMarkerAsSent(t *testing.T) {
	got, secret, err := swapping(t, fixture.Port, fixture.SecretValue, loginSecret(fixture.Port))

	// Require the field as sent
	if err != nil || got != fixture.SecretValue || secret != "" {
		t.Errorf("Swap = %q for %q, %v, want %q for none", got, secret, err, fixture.SecretValue)
	}
}

// The marker past its binding's end is turned away, naming the rule as the verdict.
func TestTunnelTurnsAwayTheMarkerPastItsBindingsEnd(t *testing.T) {
	ended := loginSecret(fixture.Port)
	ended.Until = time.Now().Add(-time.Minute)

	_, _, err := swapping(t, fixture.Port, fixture.Marker, ended)

	e, ok := errors.AsType[*refusal.Error](err)
	// Require a refusal that names the binding's end
	if !ok || e.Status != http.StatusForbidden || e.Verdict != ruleName(fixture.Secret, "expires") {
		t.Errorf("Swap = %v, want 403 naming %s", err, ruleName(fixture.Secret, "expires"))
	}
}

// The HTTPS handler answers a refusal with the proxy's HTTP answer, naming the verdict.
func TestHTTPSRefusesInHTTP(t *testing.T) {
	cage, proxySide := net.Pipe()
	t.Cleanup(func() { _ = cage.Close() })
	e := &refusal.Error{Status: http.StatusForbidden, Verdict: ruleName(fixture.Secret, "ports"), Reason: fixture.Message}
	go func() {
		defer proxySide.Close()
		httpsHandler{}.Refuse(proxySide, e)
	}()

	resp, err := http.ReadResponse(bufio.NewReader(cage), nil)

	// Stop when no answer arrives
	if err != nil {
		t.Fatalf("Refuse answered %v, want an HTTP answer", err)
	}
	_ = resp.Body.Close()
	// Require 403 Forbidden naming the verdict
	if resp.StatusCode != http.StatusForbidden || resp.Header.Get(refusal.Header) != e.Verdict {
		t.Errorf("Refuse answered %d naming %q, want %d naming %s", resp.StatusCode, resp.Header.Get(refusal.Header), http.StatusForbidden, e.Verdict)
	}
}
