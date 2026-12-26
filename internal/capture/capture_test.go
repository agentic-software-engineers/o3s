package capture_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/capsule"
	"github.com/agentic-software-engineers/o3s/internal/capture"
	"github.com/agentic-software-engineers/o3s/internal/dnswire"
	"github.com/agentic-software-engineers/o3s/internal/fakeip"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
)

// proxy stands in for the host's proxy on a TCP listener of its own, so a tunnel passes half-closes on: it records
// the target of every tunnel, refuses the targets the test names, and echoes what flows through the tunnels it opens.
// A target the test names as speaking first sends the message and ends its side, then hands what it hears to heard.
type proxy struct {
	mu          sync.Mutex
	asked       []string
	refused     map[string]bool
	speaksFirst map[string]bool
	heard       chan string
	addr        string
}

// listen opens the stand-in proxy's listener for the test's lifetime.
func (p *proxy) listen(t *testing.T) {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	// Stop when the listener fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	p.addr = l.Addr().String()
	go func() {
		// Serve each tunnel request until the listener closes
		for {
			c, err := l.Accept()
			// Stop once the listener closes
			if err != nil {
				return
			}
			go p.serve(c)
		}
	}()
}

// dial opens a connection to the stand-in proxy.
func (p *proxy) dial(ctx context.Context) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", p.addr)
}

// serve answers one tunnel request and echoes the tunnel's bytes, or each datagram of a UDP tunnel.
func (p *proxy) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	req, err := http.ReadRequest(r)
	// Leave a request that fails to arrive
	if err != nil {
		return
	}
	// Serve a request for UDP as a tunnel of datagrams
	if req.Header.Get("Upgrade") == "connect-udp" {
		p.serveDatagrams(c, r, req)
		return
	}
	p.mu.Lock()
	p.asked = append(p.asked, req.Method+" "+req.Host)
	refused, first := p.refused[req.Host], p.speaksFirst[req.Host]
	p.mu.Unlock()
	// Refuse a target the test names, with the reason and the verdict
	if refused {
		_, _ = fmt.Fprintf(c, "HTTP/1.1 403 Forbidden\r\n%s: %s\r\nContent-Length: %d\r\n\r\n%s", refusal.Header, audit.Unlisted, len(fixture.Refusal), fixture.Refusal)
		return
	}
	_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
	// Speak first and end this side, then hand on what the flow still sends
	if first {
		_, _ = io.WriteString(c, fixture.Message)
		_ = c.(*net.TCPConn).CloseWrite()
		heard, _ := io.ReadAll(r)
		p.heard <- string(heard)
		return
	}
	_, _ = io.Copy(c, r)
	_ = c.(*net.TCPConn).CloseWrite()
}

// serveDatagrams answers a request for UDP to the host and port its path names, and echoes each datagram in a capsule.
func (p *proxy) serveDatagrams(c net.Conn, r *bufio.Reader, req *http.Request) {
	segments := strings.Split(strings.Trim(strings.TrimPrefix(req.URL.Path, "/.well-known/masque/udp/"), "/"), "/")
	target := net.JoinHostPort(segments[0], segments[len(segments)-1])
	p.mu.Lock()
	p.asked = append(p.asked, "UDP "+target)
	refused := p.refused[target]
	p.mu.Unlock()
	// Refuse a target the test names
	if refused {
		_, _ = io.WriteString(c, "HTTP/1.1 403 Forbidden\r\n\r\n")
		return
	}
	_, _ = io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: connect-udp\r\nCapsule-Protocol: ?1\r\n\r\n")
	// Echo every datagram until the capture ends the tunnel
	for {
		d, err := capsule.ReadDatagram(r)
		// Stop once the tunnel ends
		if err != nil {
			return
		}
		// Stop once the echo fails to go out
		if err := capsule.WriteDatagram(c, d); err != nil {
			return
		}
	}
}

// targets are the tunnels the stand-in proxy was asked for.
func (p *proxy) targets() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.asked...)
}

// hostDNS stands in for the host's DNS: it answers every A query with the fixture's address.
func hostDNS(t *testing.T) capture.Dial {
	t.Helper()
	return func(context.Context) (net.Conn, error) {
		here, there := net.Pipe()
		go func() {
			defer there.Close()
			q, err := dnswire.ReadFrame(there)
			// Leave a query that fails to arrive
			if err != nil {
				return
			}
			var m dnsmessage.Message
			// Leave a query that fails to parse
			if err := m.Unpack(q); err != nil {
				return
			}
			m.Response = true
			m.Answers = []dnsmessage.Resource{{
				Header: dnsmessage.ResourceHeader{Name: m.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 300},
				Body:   &dnsmessage.AResource{A: netip.MustParseAddr(fixture.Address).As4()},
			}}
			a, _ := m.Pack()
			_ = dnswire.WriteFrame(there, a)
		}()
		return here, nil
	}
}

// aCapture is a capture on a fresh store whose flows reach the stand-in proxy, each flow arriving for the original
// destination the test sets.
func aCapture(t *testing.T, p *proxy, origin *netip.AddrPort) (*capture.Capture, *fakeip.Store) {
	t.Helper()
	p.listen(t)
	store := fakeip.New(fakeip.Options{})
	c := capture.New(capture.Options{
		Store:  store,
		Proxy:  p.dial,
		DNS:    hostDNS(t),
		Origin: func(net.Conn) (netip.AddrPort, error) { return *origin, nil },
	})
	return c, store
}

// serveStreams serves the capture's streams on a listener of the test's own and hands back its address.
func serveStreams(t *testing.T, c *capture.Capture) string {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	// Stop when the listener fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { _ = c.Streams(ctx, l); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return l.Addr().String()
}

// roundTrip sends the message through a captured connection and reads what comes back until the far side ends.
func roundTrip(t *testing.T, addr string) string {
	t.Helper()
	got, _ := exchange(t, addr, fixture.Message)
	return got
}

// exchange sends the text through a captured connection and reads what comes back until the far side ends, with the
// way it ended.
func exchange(t *testing.T, addr, text string) (string, error) {
	t.Helper()
	conn := dialCapture(t, addr)
	_, _ = io.WriteString(conn, text)
	_ = conn.(*net.TCPConn).CloseWrite()
	got, err := io.ReadAll(conn)
	return string(got), err
}

// dialCapture opens a connection to the capture's listener for the test's lifetime.
func dialCapture(t *testing.T, addr string) net.Conn {
	t.Helper()
	var d net.Dialer
	conn, err := d.DialContext(t.Context(), "tcp", addr)
	// Stop when the connection fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	return conn
}

// A flow to a stand-in address reaches the proxy as a tunnel to the name the address stands for.
func TestStreamsTunnelAFlowToItsName(t *testing.T) {
	p := &proxy{}
	var origin netip.AddrPort
	c, store := aCapture(t, p, &origin)
	addr, err := store.Address(fixture.Host)
	// Stop when the name gets no address
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	origin = netip.AddrPortFrom(addr, 443)

	got := roundTrip(t, serveStreams(t, c))

	// Require the flow's bytes back through the tunnel
	if got != fixture.Message {
		t.Errorf("echo = %q, want %q", got, fixture.Message)
	}
	// Require the tunnel named by the host
	if want := []string{"CONNECT " + fixture.Host + ":443"}; !slices.Equal(p.targets(), want) {
		t.Errorf("proxy asked %q, want %q", p.targets(), want)
	}
}

// A flow to a real address reaches the proxy as a tunnel to that address, which the proxy's rules decide on.
func TestStreamsTunnelAFlowToARealAddress(t *testing.T) {
	p := &proxy{}
	origin := netip.AddrPortFrom(netip.MustParseAddr(fixture.Address), 22)
	c, _ := aCapture(t, p, &origin)

	got := roundTrip(t, serveStreams(t, c))

	// Require the tunnel named by the address and the bytes back through it
	if want := []string{"CONNECT " + fixture.Address + ":22"}; got != fixture.Message || !slices.Equal(p.targets(), want) {
		t.Errorf("echo %q, proxy asked %q, want %q", got, p.targets(), want)
	}
}

// A flow whose far side ends first still carries what the flow sends after that.
func TestStreamsCarryAFlowOnAfterTheFarSideEnds(t *testing.T) {
	origin := netip.AddrPortFrom(netip.MustParseAddr(fixture.Address), 22)
	p := &proxy{speaksFirst: map[string]bool{origin.String(): true}, heard: make(chan string, 1)}
	c, _ := aCapture(t, p, &origin)
	var d net.Dialer
	conn, err := d.DialContext(t.Context(), "tcp", serveStreams(t, c))
	// Stop when the connection fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	greeting, _ := io.ReadAll(conn)
	_, _ = io.WriteString(conn, fixture.Message)
	_ = conn.(*net.TCPConn).CloseWrite()

	// Require the far side's message first and the flow's message at the far side after it ended
	select {
	case heard := <-p.heard:
		// Report a message that changed on the way
		if string(greeting) != fixture.Message || heard != fixture.Message {
			t.Errorf("flow read %q, far side heard %q, want %q both ways", greeting, heard, fixture.Message)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("far side heard nothing, want %q", fixture.Message)
	}
}

// A flow to a stand-in address that names nothing ends without a tunnel.
func TestStreamsEndAFlowToAnUnknownStandIn(t *testing.T) {
	p := &proxy{}
	origin := netip.AddrPortFrom(netip.MustParseAddr(fixture.StandInAddress).Next(), 443)
	c, _ := aCapture(t, p, &origin)

	got := roundTrip(t, serveStreams(t, c))

	// Require the flow ended with nothing asked of the proxy
	if got != "" || len(p.targets()) != 0 {
		t.Errorf("echo %q, proxy asked %q, want nothing", got, p.targets())
	}
}

// refusedFlow is a capture whose flows arrive for the refused name's stand-in address on the port, and whose proxy
// refuses that name.
func refusedFlow(t *testing.T, p *proxy, port uint16) *capture.Capture {
	t.Helper()
	p.refused = map[string]bool{net.JoinHostPort(fixture.RefusedName, strconv.Itoa(int(port))): true}
	var origin netip.AddrPort
	c, store := aCapture(t, p, &origin)
	addr, _ := store.Address(fixture.RefusedName)
	origin = netip.AddrPortFrom(addr, port)
	return c
}

// A TLS flow the proxy refuses reads the access_denied alert.
func TestStreamsAnswerARefusedTLSFlowWithAccessDenied(t *testing.T) {
	c := refusedFlow(t, &proxy{}, fixture.Port)
	conn := dialCapture(t, serveStreams(t, c))

	err := tls.Client(conn, &tls.Config{ServerName: fixture.RefusedName, MinVersion: tls.VersionTLS12}).HandshakeContext(t.Context())

	// Require the handshake ended by the alert
	if err == nil || !strings.Contains(err.Error(), "tls: access denied") {
		t.Errorf("handshake = %v, want the access_denied alert", err)
	}
}

// A flow the proxy refuses in a protocol the capture leaves unnamed ends with a reset, without any byte through.
func TestStreamsResetAFlowTheProxyRefusesInAnotherProtocol(t *testing.T) {
	p := &proxy{}
	c := refusedFlow(t, p, fixture.Port)

	got, err := exchange(t, serveStreams(t, c), fixture.Message)

	// Require a reset after the one refused tunnel
	if got != "" || err == nil || errors.Is(err, io.EOF) || len(p.targets()) != 1 {
		t.Errorf("echo %q, %v, proxy asked %q, want a reset after one refused tunnel", got, err, p.targets())
	}
}

// An SSH flow the proxy refuses ends with a reset, without any byte through.
func TestStreamsResetARefusedSSHFlow(t *testing.T) {
	p := &proxy{}
	c := refusedFlow(t, p, fixture.OtherPort)

	got, err := exchange(t, serveStreams(t, c), fixture.SSHBanner)

	// Require a reset after the one refused tunnel
	if got != "" || err == nil || errors.Is(err, io.EOF) || len(p.targets()) != 1 {
		t.Errorf("echo %q, %v, proxy asked %q, want a reset after one refused tunnel", got, err, p.targets())
	}
}

// query asks for the name's address.
func query(t *testing.T, name string) []byte {
	t.Helper()
	m := dnsmessage.Message{ID: 9, RecursionDesired: true, Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(name + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}
	q, err := m.Pack()
	// Stop when the query fails to build
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return q
}

// standIn reads the address an answer gives.
func standIn(t *testing.T, a []byte) netip.Addr {
	t.Helper()
	var m dnsmessage.Message
	// Stop when the answer fails to parse or holds no address
	if err := m.Unpack(a); err != nil || len(m.Answers) != 1 {
		t.Fatalf("answer %x: %v, %d answers", a, err, len(m.Answers))
	}
	return netip.AddrFrom4(m.Answers[0].Body.(*dnsmessage.AResource).A)
}

// A query over UDP gets the stand-in address of the name, which the store names back.
func TestDatagramsAnswerWithTheStandIn(t *testing.T) {
	var origin netip.AddrPort
	c, store := aCapture(t, &proxy{}, &origin)
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	// Stop when the socket fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	go func() { _ = c.Datagrams(t.Context(), pc) }()
	var d net.Dialer
	client, _ := d.DialContext(t.Context(), "udp", pc.LocalAddr().String())
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))

	_, _ = client.Write(query(t, fixture.Host))
	buf := make([]byte, 1500)
	n, err := client.Read(buf)

	// Stop when no answer arrives
	if err != nil {
		t.Fatalf("read answer: %v", err)
	}
	addr := standIn(t, buf[:n])
	// Require a stand-in address that names the host
	if name, err := store.Name(addr); err != nil || name != fixture.Host || !fakeip.Range.Contains(addr) {
		t.Errorf("answer %s names %q, %v, want a stand-in for %q", addr, name, err, fixture.Host)
	}
}

// A query over TCP gets the stand-in address of the name.
func TestDNSStreamsAnswerWithTheStandIn(t *testing.T) {
	var origin netip.AddrPort
	c, store := aCapture(t, &proxy{}, &origin)
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	// Stop when the listener fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	go func() { _ = c.DNSStreams(t.Context(), l) }()
	var d net.Dialer
	conn, _ := d.DialContext(t.Context(), "tcp", l.Addr().String())
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	a, err := dnswire.Exchange(conn, query(t, fixture.Host))

	// Stop when no answer arrives
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	// Require a stand-in address that names the host
	if name, _ := store.Name(standIn(t, a)); name != fixture.Host {
		t.Errorf("answer names %q, want %q", name, fixture.Host)
	}
}
