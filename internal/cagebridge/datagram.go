package cagebridge

import (
	"context"
	"math"
	"net"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/dnswire"
)

// exchangeTimeout bounds one query's trip to the socket and back.
const exchangeTimeout = 5 * time.Second

// Datagrams answers every UDP query on the packet connection through the socket, which speaks DNS over a stream, until
// the context ends, apart from the names it holds itself, which names answers. An answer larger than the client takes
// over UDP comes back cut short with truncation set, so the client asks again over TCP.
func Datagrams(ctx context.Context, pc net.PacketConn, sock string, names Names) error {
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
			// Answer a name the bridge holds itself
			if a, ok := names.answer(q, addr); ok {
				_, _ = pc.WriteTo(a, addr)
				return
			}
			a, err := exchange(ctx, sock, q)
			// Leave a query unanswered whose socket stays silent, so the client asks again
			if err != nil {
				return
			}
			_, _ = pc.WriteTo(dnswire.Fit(q, a), addr)
		})
	}
}

// exchange sends one query over the socket and reads its answer.
func exchange(ctx context.Context, sock string, q []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", sock)
	// Hand back a socket out of reach
	if err != nil {
		return nil, err
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	_ = c.SetDeadline(deadline)
	return dnswire.Exchange(c, q)
}
