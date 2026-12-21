package capture_test

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/capture"
	"github.com/agentic-software-engineers/o3s/internal/fakeip"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// source stands in for the capture's UDP listener: it hands over the datagrams the test sends it.
type source struct {
	in     chan capture.Datagram
	closed chan struct{}
}

// Next hands over the next datagram the test sends, until the source closes.
func (s *source) Next(b []byte) (capture.Datagram, error) {
	// Hand over the next datagram, or report the source closed
	select {
	case d := <-s.in:
		d.Payload = b[:copy(b, d.Payload)]
		return d, nil
	case <-s.closed:
		return capture.Datagram{}, net.ErrClosed
	}
}

// Close ends the source.
func (s *source) Close() error {
	close(s.closed)
	return nil
}

// flows is a capture serving UDP flows from the test's source, each flow's socket a loopback socket that answers the
// flow's client, handed to sockets as it opens.
type flows struct {
	capture *capture.Capture
	store   *fakeip.Store
	source  *source
	sockets chan *net.UDPConn
}

// aFlowCapture serves the capture's UDP flows on a fresh store until the test ends, the flows reaching the stand-in
// proxy.
func aFlowCapture(t *testing.T, p *proxy) *flows {
	t.Helper()
	p.listen(t)
	f := &flows{store: fakeip.New(fakeip.Options{}), source: &source{in: make(chan capture.Datagram), closed: make(chan struct{})}, sockets: make(chan *net.UDPConn, 8)}
	f.capture = capture.New(capture.Options{
		Store: f.store,
		Proxy: p.dial,
		DNS:   hostDNS(t),
		Flow: func(_, from netip.AddrPort) (net.Conn, error) {
			c, err := net.DialUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}, net.UDPAddrFromAddrPort(from))
			// Hand on a socket that opens, so the test may send to it as the kernel steers a flow's later datagrams
			if err == nil {
				f.sockets <- c
			}
			return c, err
		},
	})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { _ = f.capture.Flows(ctx, f.source); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return f
}

// client is a UDP socket of the test's own that sends a flow's datagrams.
func client(t *testing.T) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	// Stop when the socket fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// send hands the capture a datagram from the client to the destination, as the listener takes it.
func (f *flows) send(c *net.UDPConn, to netip.AddrPort, payload string) {
	f.source.in <- capture.Datagram{From: c.LocalAddr().(*net.UDPAddr).AddrPort(), To: to, Payload: []byte(payload)}
}

// answers reads the datagrams the client gets until none comes for a moment.
func answers(c *net.UDPConn) []string {
	var got []string
	b := make([]byte, 1500)
	// Read every answer that arrives in time
	for {
		_ = c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, err := c.Read(b)
		// Stop once no answer arrives in time
		if err != nil {
			return got
		}
		got = append(got, string(b[:n]))
	}
}

// A UDP flow to a stand-in address reaches the proxy as a UDP tunnel to the name the address stands for, and the
// answers come back to the client.
func TestFlowsTunnelADatagramToItsName(t *testing.T) {
	p := &proxy{}
	f := aFlowCapture(t, p)
	addr, _ := f.store.Address(fixture.Host)
	c := client(t)

	f.send(c, netip.AddrPortFrom(addr, fixture.Port), fixture.Message)
	got := answers(c)

	// Require the echo back and one tunnel to the name
	if !slices.Equal(got, []string{fixture.Message}) || !slices.Equal(p.targets(), []string{"UDP " + fixture.Host + ":443"}) {
		t.Errorf("answers %q, proxy asked %q, want the echo and one UDP tunnel to %s:443", got, p.targets(), fixture.Host)
	}
}

// The datagrams of one flow share its tunnel, whether the listener takes them or the kernel steers them to the flow's
// own socket.
func TestFlowsCarryEveryDatagramOfAFlowOnOneTunnel(t *testing.T) {
	p := &proxy{}
	f := aFlowCapture(t, p)
	addr, _ := f.store.Address(fixture.Host)
	to := netip.AddrPortFrom(addr, fixture.Port)
	c := client(t)

	f.send(c, to, "one")
	first := answers(c)
	f.send(c, to, "two")
	second := answers(c)
	own := <-f.sockets
	_, _ = c.WriteToUDP([]byte("three"), own.LocalAddr().(*net.UDPAddr))
	third := answers(c)

	// Require every echo back through one tunnel
	if got := slices.Concat(first, second, third); !slices.Equal(got, []string{"one", "two", "three"}) || len(p.targets()) != 1 {
		t.Errorf("answers %q, proxy asked %q, want one, two and three through one tunnel", got, p.targets())
	}
}

// A UDP flow to a real address reaches the proxy as a tunnel to the address itself.
func TestFlowsTunnelADatagramToARealAddress(t *testing.T) {
	p := &proxy{}
	f := aFlowCapture(t, p)
	c := client(t)

	f.send(c, netip.AddrPortFrom(netip.MustParseAddr(fixture.Address), fixture.Port), fixture.Message)
	got := answers(c)

	// Require the echo back through a tunnel to the address
	if !slices.Equal(got, []string{fixture.Message}) || !slices.Equal(p.targets(), []string{"UDP " + fixture.Address + ":443"}) {
		t.Errorf("answers %q, proxy asked %q, want the echo through a UDP tunnel to %s:443", got, p.targets(), fixture.Address)
	}
}

// A UDP flow the proxy refuses gets no answer, and its later datagrams ask the proxy no more.
func TestFlowsDropAFlowTheProxyRefuses(t *testing.T) {
	p := &proxy{refused: map[string]bool{fixture.RefusedName + ":443": true}}
	f := aFlowCapture(t, p)
	addr, _ := f.store.Address(fixture.RefusedName)
	to := netip.AddrPortFrom(addr, fixture.Port)
	c := client(t)

	f.send(c, to, "one")
	f.send(c, to, "two")
	got := answers(c)

	// Require silence and one refused tunnel
	if len(got) != 0 || len(p.targets()) != 1 {
		t.Errorf("answers %q, proxy asked %q, want none and one refused tunnel", got, p.targets())
	}
}

// A UDP flow to a stand-in address that names nothing gets no answer and asks nothing of the proxy.
func TestFlowsDropAFlowToAnUnknownStandIn(t *testing.T) {
	p := &proxy{}
	f := aFlowCapture(t, p)
	c := client(t)

	f.send(c, netip.AddrPortFrom(netip.MustParseAddr(fixture.StandInAddress).Next(), fixture.Port), fixture.Message)
	got := answers(c)

	// Require silence with nothing asked of the proxy
	if len(got) != 0 || len(p.targets()) != 0 {
		t.Errorf("answers %q, proxy asked %q, want nothing", got, p.targets())
	}
}

// A flow that stays quiet past its idle time ends, so the next datagram from the same source opens a tunnel anew.
func TestFlowsEndAQuietFlow(t *testing.T) {
	defer capture.SetFlowIdle(100 * time.Millisecond)()
	p := &proxy{}
	f := aFlowCapture(t, p)
	addr, _ := f.store.Address(fixture.Host)
	to := netip.AddrPortFrom(addr, fixture.Port)
	c := client(t)

	f.send(c, to, "one")
	first := answers(c)
	f.send(c, to, "two")
	second := answers(c)

	// Require both echoes, each through a tunnel of its own
	if got := slices.Concat(first, second); !slices.Equal(got, []string{"one", "two"}) || len(p.targets()) != 2 {
		t.Errorf("answers %q, proxy asked %q, want one and two through two tunnels", got, p.targets())
	}
}
