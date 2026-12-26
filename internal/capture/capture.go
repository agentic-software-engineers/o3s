// Package capture carries every flow a network namespace sends out to the host's proxy. Its rules send each TCP flow
// to one listener, which reads where the flow was headed, and each DNS query to the capture's own DNS server, which
// answers every name with a stand-in address. A flow to a stand-in address reaches the proxy as a tunnel to the name
// the address stands for, so the host's rules decide on names alone.
package capture

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fakeip"
	"github.com/agentic-software-engineers/o3s/internal/gatedns"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
)

// exchangeTimeout bounds one query's trip to the host's DNS and back.
const exchangeTimeout = 5 * time.Second

// firstByteWait bounds how long a refused flow takes to send the first byte that names its protocol.
const firstByteWait = time.Second

// Dial opens a connection to one of the host's services.
type Dial func(ctx context.Context) (net.Conn, error)

// Options are what a capture works with.
type Options struct {
	// Store holds the stand-in addresses and the names they stand for.
	Store *fakeip.Store
	// Proxy reaches the host's proxy, which takes CONNECT.
	Proxy Dial
	// DNS reaches the host's DNS, which speaks DNS over a stream.
	DNS Dial
	// Origin reads where a captured connection was headed.
	Origin func(net.Conn) (netip.AddrPort, error)
	// Flow opens the socket of one UDP flow, which sends from the flow's destination to its source and takes the
	// datagrams the source sends after the first.
	Flow func(to, from netip.AddrPort) (net.Conn, error)
	// Log takes the capture's diagnostics.
	Log *slog.Logger
}

// Capture serves the captured flows and DNS queries of one network namespace.
type Capture struct {
	o       Options
	answers *gatedns.Answers
	// idle is how long a UDP flow stays open while no datagram passes either way.
	idle time.Duration
}

// New makes a capture with the options.
func New(o Options) *Capture {
	// Discard the log lines while the options leave the log empty
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	c := &Capture{o: o, idle: flowIdle}
	c.answers = gatedns.New(o.Store, c.exchange)
	return c
}

// closeWriter is a connection that can end its writing side alone.
type closeWriter interface {
	CloseWrite() error
}

// Streams carries every connection the listener takes to the host's proxy, until the context ends.
func (c *Capture) Streams(ctx context.Context, l net.Listener) error {
	return accept(ctx, l, c.carry)
}

// accept hands each connection the listener takes to the handler, until the context ends, and waits for the handlers.
func accept(ctx context.Context, l net.Listener, handle func(context.Context, net.Conn)) error {
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	// Take connections until the listener closes
	for {
		conn, err := l.Accept()
		// Report a clean stop once the context ends, and any other failure as it is
		if err != nil {
			// Stop cleanly once the context ends
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		wg.Go(func() {
			defer conn.Close()
			handle(ctx, conn)
		})
	}
}

// carry tunnels one connection to the name or address it was headed for, and ends it where the name stays unknown or
// the proxy refuses it, telling the client why in its own protocol.
func (c *Capture) carry(ctx context.Context, conn net.Conn) {
	dst, err := c.o.Origin(conn)
	// End a connection whose destination stays unknown
	if err != nil {
		c.o.Log.Info("capture: destination unknown", "from", conn.RemoteAddr(), "err", err)
		return
	}
	host, done, err := c.target(dst.Addr())
	// End a connection to a stand-in address that names nothing
	if err != nil {
		c.o.Log.Info("capture: stand-in names nothing", "to", dst, "err", err)
		return
	}
	defer done()
	up, r, err := c.tunnel(ctx, net.JoinHostPort(host, strconv.Itoa(int(dst.Port()))))
	// End a connection the proxy refuses or stays out of reach for
	if err != nil {
		c.o.Log.Info("capture: no tunnel", "to", host, "port", dst.Port(), "err", err)
		// Tell the client of a refused connection why
		if e, ok := errors.AsType[*refusal.Error](err); ok {
			refusal.Answer(conn, kindOf(conn), e)
		}
		return
	}
	defer up.Close()
	var wg sync.WaitGroup
	wg.Go(func() {
		_, _ = io.Copy(up, conn)
		closeWrite(up)
	})
	_, _ = io.Copy(conn, r)
	closeWrite(conn)
	wg.Wait()
}

// kindOf names the protocol a connection opens with by its first byte, waiting a moment at most for it.
func kindOf(conn net.Conn) refusal.Kind {
	_ = conn.SetReadDeadline(time.Now().Add(firstByteWait))
	defer func() { _ = conn.SetReadDeadline(time.Time{}) }()
	first := make([]byte, 1)
	// Leave a connection unnamed whose first byte stays away
	if _, err := io.ReadFull(conn, first); err != nil {
		return refusal.Other
	}
	return refusal.Classify(first[0])
}

// closeWrite passes the end of one direction on as a half-close where the connection allows it, so the other
// direction carries on until its own end.
func closeWrite(c net.Conn) {
	// Half-close a connection that can end its writing side alone
	if cw, ok := c.(closeWriter); ok {
		_ = cw.CloseWrite()
	}
}

// target names the host a destination address stands for, counted as a flow until done is called, or the address
// itself where it stands for nothing.
func (c *Capture) target(addr netip.Addr) (string, func(), error) {
	// Name a real address by itself
	if !c.o.Store.Contains(addr) {
		return addr.String(), func() {}, nil
	}
	f, err := c.o.Store.Open(addr)
	// Report a stand-in address that names nothing
	if err != nil {
		return "", nil, err
	}
	return f.Name(), f.Close, nil
}

// tunnel asks the proxy for a tunnel to the address and hands back the open connection with the reader that holds
// whatever the far side sent past the proxy's answer.
func (c *Capture) tunnel(ctx context.Context, addr string) (net.Conn, *bufio.Reader, error) {
	return c.ask(ctx, fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", addr, addr), http.MethodConnect, http.StatusOK, addr)
}

// ask sends the proxy a request for a tunnel to the address and hands back the open connection with the reader that
// holds what follows the proxy's answer, where the proxy answers with the status the request expects.
func (c *Capture) ask(ctx context.Context, request, method string, want int, addr string) (net.Conn, *bufio.Reader, error) {
	up, err := c.o.Proxy(ctx)
	// Hand back a proxy out of reach
	if err != nil {
		return nil, nil, err
	}
	// Hand back a request that fails to go out
	if _, err := io.WriteString(up, request); err != nil {
		_ = up.Close()
		return nil, nil, err
	}
	r := bufio.NewReader(up)
	resp, err := http.ReadResponse(r, &http.Request{Method: method})
	// Hand back an answer that fails to arrive
	if err != nil {
		_ = up.Close()
		return nil, nil, err
	}
	// Turn away a tunnel the proxy refuses, with the proxy's answer
	if resp.StatusCode != want {
		e := refusal.Read(resp, addr)
		_ = up.Close()
		return nil, nil, e
	}
	// Close the body of a CONNECT answer, which holds nothing, and leave an upgrade's stream to the reader
	if method == http.MethodConnect {
		_ = resp.Body.Close()
	}
	return up, r, nil
}
