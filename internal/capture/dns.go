package capture

import (
	"context"
	"math"
	"net"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/dnswire"
)

// streamIdle is how long a DNS stream may stay silent before the capture closes it.
const streamIdle = 30 * time.Second

// Datagrams answers every UDP query on the packet connection until the context ends. An answer larger than the client
// takes over UDP comes back cut short with truncation set, so the client asks again over TCP.
func (c *Capture) Datagrams(ctx context.Context, pc net.PacketConn) error {
	stop := context.AfterFunc(ctx, func() { _ = pc.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	buf := make([]byte, math.MaxUint16)
	// Answer queries until the connection closes
	for {
		n, addr, err := pc.ReadFrom(buf)
		// Report a clean stop once the context ends, and any other failure as it is
		if err != nil {
			// Stop cleanly once the context ends
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		q := append([]byte(nil), buf[:n]...)
		wg.Go(func() {
			a, err := c.answers.Answer(ctx, q)
			// Leave a query unanswered while the host's DNS stays silent, so the client asks again
			if err != nil {
				return
			}
			_, _ = pc.WriteTo(dnswire.Fit(q, a), addr)
		})
	}
}

// DNSStreams answers the queries of every TCP connection the listener takes, until the context ends.
func (c *Capture) DNSStreams(ctx context.Context, l net.Listener) error {
	return accept(ctx, l, c.answerStream)
}

// answerStream answers the queries of one TCP connection in turn, until it ends or stays silent past its idle time.
func (c *Capture) answerStream(ctx context.Context, conn net.Conn) {
	// Answer each query as it arrives
	for {
		_ = conn.SetReadDeadline(time.Now().Add(streamIdle))
		q, err := dnswire.ReadFrame(conn)
		// End a stream that ends or stays silent
		if err != nil {
			return
		}
		a, err := c.answers.Answer(ctx, q)
		// End a stream while the host's DNS stays silent, so the client asks again
		if err != nil {
			return
		}
		// End a stream whose answer fails to go out
		if err := dnswire.WriteFrame(conn, a); err != nil {
			return
		}
	}
}

// exchange asks the host's DNS one query over a stream of its own.
func (c *Capture) exchange(ctx context.Context, q []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	conn, err := c.o.DNS(ctx)
	// Hand back a host's DNS out of reach
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	return dnswire.Exchange(conn, q)
}
