package capture

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/capsule"
)

// flowIdle is how long a UDP flow stays open while no datagram passes either way, as long as the proxy keeps its
// tunnel.
var flowIdle = 2 * time.Minute

// flowQueue is how many datagrams a flow holds while its tunnel opens, past which it drops them as a full link does.
const flowQueue = 64

// Datagram is one datagram of a captured UDP flow, with its source and the destination it was headed for.
type Datagram struct {
	From, To netip.AddrPort
	Payload  []byte
}

// FlowSource hands over the datagrams that open a captured UDP flow, or join one before its own socket takes them.
type FlowSource interface {
	// Next reads the next datagram, its payload held in the buffer.
	Next(b []byte) (Datagram, error)
	// Close ends the source, so Next returns.
	Close() error
}

// flowKey names a UDP flow by its source and the destination it was headed for.
type flowKey struct {
	from, to netip.AddrPort
}

// flow is one UDP flow's queue of datagrams on their way to its tunnel.
type flow struct {
	queue chan []byte
	done  chan struct{}
}

// pass queues a datagram for the flow's tunnel, and drops it where the queue is full or the flow has ended.
func (f *flow) pass(d []byte) {
	select {
	case f.queue <- d:
	case <-f.done:
	default:
	}
}

// Flows carries every UDP flow the source hands over to the host's proxy, each on a tunnel of its own, until the
// context ends.
func (c *Capture) Flows(ctx context.Context, src FlowSource) error {
	stop := context.AfterFunc(ctx, func() { _ = src.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	var mu sync.Mutex
	flows := map[flowKey]*flow{}
	b := make([]byte, capsule.MaxDatagram)
	// Pass every datagram on to its flow until the source closes
	for {
		d, err := src.Next(b)
		// Report a clean stop once the context ends, and any other failure as it is
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		key := flowKey{d.From, d.To}
		mu.Lock()
		f, ok := flows[key]
		// Open a flow for a datagram that starts one
		if !ok {
			f = &flow{queue: make(chan []byte, flowQueue), done: make(chan struct{})}
			flows[key] = f
			wg.Go(func() {
				c.carryFlow(ctx, key, f)
				mu.Lock()
				delete(flows, key)
				mu.Unlock()
				close(f.done)
			})
		}
		mu.Unlock()
		f.pass(append([]byte(nil), d.Payload...))
	}
}

// carryFlow tunnels one UDP flow to the name or address it was headed for, and answers its source from the
// destination, until the flow stays quiet past its idle time. A flow whose name stays unknown or the proxy refuses
// drops its datagrams until it stays quiet.
func (c *Capture) carryFlow(ctx context.Context, key flowKey, f *flow) {
	host, done, err := c.target(key.to.Addr())
	// Drop a flow to a stand-in address that names nothing
	if err != nil {
		c.o.Log.Info("capture: stand-in names nothing", "to", key.to, "err", err)
		c.drain(ctx, f)
		return
	}
	defer done()
	own, err := c.o.Flow(key.to, key.from)
	// Drop a flow whose own socket fails to open
	if err != nil {
		c.o.Log.Info("capture: no socket for the flow", "from", key.from, "to", key.to, "err", err)
		c.drain(ctx, f)
		return
	}
	defer own.Close()
	up, r, err := c.datagramTunnel(ctx, net.JoinHostPort(host, strconv.Itoa(int(key.to.Port()))))
	// Drop a flow the proxy refuses or stays out of reach for
	if err != nil {
		c.o.Log.Info("capture: no tunnel", "to", host, "port", key.to.Port(), "network", "udp", "err", err)
		c.drain(ctx, f)
		return
	}
	defer up.Close()
	ended := make(chan struct{})
	var once sync.Once
	end := func() {
		once.Do(func() {
			close(ended)
			_ = up.Close()
			_ = own.Close()
		})
	}
	stop := context.AfterFunc(ctx, end)
	defer stop()
	idle := time.AfterFunc(c.idle, end)
	defer idle.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	defer end()
	wg.Go(func() {
		b := make([]byte, capsule.MaxDatagram)
		// Queue every datagram the kernel steers to the flow's own socket, until the flow ends
		for {
			n, err := own.Read(b)
			// Stop once the flow ends
			if err != nil {
				return
			}
			f.pass(append([]byte(nil), b[:n]...))
		}
	})
	wg.Go(func() {
		defer end()
		// Answer the source with every datagram the tunnel brings, until the tunnel ends
		for {
			d, err := capsule.ReadDatagram(r)
			// Stop once the tunnel ends
			if err != nil {
				return
			}
			idle.Reset(c.idle)
			_, _ = own.Write(d)
		}
	})
	// Send every queued datagram through the tunnel, until the flow ends
	for {
		select {
		case d := <-f.queue:
			idle.Reset(c.idle)
			// End the flow once the tunnel takes no more
			if err := capsule.WriteDatagram(up, d); err != nil {
				return
			}
		case <-ended:
			return
		}
	}
}

// drain drops a flow's datagrams until it stays quiet past its idle time, so its retries ask the proxy no more.
func (c *Capture) drain(ctx context.Context, f *flow) {
	idle := time.NewTimer(c.idle)
	defer idle.Stop()
	// Drop every datagram until the flow stays quiet or the context ends
	for {
		select {
		case <-f.queue:
			idle.Reset(c.idle)
		case <-idle.C:
			return
		case <-ctx.Done():
			return
		}
	}
}

// datagramTunnel asks the proxy for UDP to the address, as an HTTP/1.1 upgrade to connect-udp on RFC 9298's default
// path, and hands back the open connection with the reader that holds the capsules past the proxy's answer.
func (c *Capture) datagramTunnel(ctx context.Context, addr string) (net.Conn, *bufio.Reader, error) {
	host, port, _ := net.SplitHostPort(addr)
	up, err := c.o.Proxy(ctx)
	// Hand back a proxy out of reach
	if err != nil {
		return nil, nil, err
	}
	path := "/.well-known/masque/udp/" + url.PathEscape(host) + "/" + port + "/"
	// Hand back a request that fails to go out
	if _, err := fmt.Fprintf(up, "GET %s HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: connect-udp\r\nCapsule-Protocol: ?1\r\n\r\n", path, addr); err != nil {
		_ = up.Close()
		return nil, nil, err
	}
	r := bufio.NewReader(up)
	resp, err := http.ReadResponse(r, &http.Request{Method: http.MethodGet})
	// Hand back an answer that fails to arrive
	if err != nil {
		_ = up.Close()
		return nil, nil, err
	}
	// Turn away a tunnel the proxy refuses
	if resp.StatusCode != http.StatusSwitchingProtocols {
		_ = resp.Body.Close()
		_ = up.Close()
		return nil, nil, fmt.Errorf("%w: %s to %s over UDP", ErrRefused, resp.Status, addr)
	}
	return up, r, nil
}
