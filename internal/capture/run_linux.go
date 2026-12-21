package capture

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"syscall"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sys/unix"

	"github.com/agentic-software-engineers/o3s/internal/fakeip"
)

// Run loads the capture's rules into the namespace and serves its listeners and DNS server until the context ends.
// The DNS server binds the gate's address ahead of the link that carries it, so the order of the boot leaves it be.
func (c *Capture) Run(ctx context.Context) error {
	// Hand back rules nft turns away
	if err := Apply(ctx); err != nil {
		return err
	}
	freebind := net.ListenConfig{Control: func(_, _ string, rc syscall.RawConn) error {
		var serr error
		err := rc.Control(func(fd uintptr) { serr = unix.SetsockoptInt(int(fd), unix.SOL_IP, unix.IP_FREEBIND, 1) })
		// Hand back a control call that fails
		if err != nil {
			return err
		}
		return serr
	}}
	dnsAddr := netip.AddrPortFrom(fakeip.Gate, DNSPort).String()
	var lc net.ListenConfig
	streams, err := lc.Listen(ctx, "tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(StreamPort)))
	// Hand back a listener that fails to open
	if err != nil {
		return err
	}
	dnsStreams, err := freebind.Listen(ctx, "tcp4", dnsAddr)
	// Hand back a DNS listener that fails to open
	if err != nil {
		_ = streams.Close()
		return err
	}
	datagrams, err := freebind.ListenPacket(ctx, "udp4", dnsAddr)
	// Hand back a DNS socket that fails to open
	if err != nil {
		_ = streams.Close()
		_ = dnsStreams.Close()
		return err
	}
	flows, err := listenFlows(ctx)
	// Hand back a UDP listener that fails to open
	if err != nil {
		_ = streams.Close()
		_ = dnsStreams.Close()
		_ = datagrams.Close()
		return err
	}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return c.Streams(ctx, streams) })
	g.Go(func() error { return c.Flows(ctx, flows) })
	g.Go(func() error { return c.DNSStreams(ctx, dnsStreams) })
	g.Go(func() error { return c.Datagrams(ctx, datagrams) })
	return g.Wait()
}
