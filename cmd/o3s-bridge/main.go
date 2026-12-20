// Command o3s-bridge runs inside the cage: it carries the cage's proxy and DNS ports to the host's sockets, tunnels the
// connections the packet filter redirects from the containers inside to the hosts they name, and opens the tunnels ssh
// asks for through the proxy.
//
//	o3s-bridge serve [-sockets DIR] [-proxy ADDR,...] [-dns ADDR] [-transparent ADDR]
//	o3s-bridge connect HOST PORT [-sockets DIR]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/agentic-software-engineers/o3s/internal/cagebridge"
	"github.com/agentic-software-engineers/o3s/internal/selfcopy"
)

// Where the bridge listens and finds the host's sockets by default.
const (
	defaultSockets = "/run/o3s"
	// Every address of the cage, so the containers inside reach the proxy by its name too, and the IPv6 loopback
	defaultProxy = "0.0.0.0:3128,[::1]:3128"
	// Every address of the cage on its own port, where the packet filter redirects the queries of the containers inside,
	// and the loopback the cage's own resolver asks last, the port the health check waits for
	defaultDNS = "0.0.0.0:1053,127.0.0.53:53"
	// Every address of the cage, where the packet filter redirects the connections of the containers inside
	defaultTransparent = "0.0.0.0:3129"
)

// proxyName is the name the proxy answers to, from the cage and from every container inside it.
const proxyName = "proxy.o3s.internal"

// errUsage reports a command line outside the bridge's commands.
var errUsage = errors.New("usage: o3s-bridge serve [-sockets DIR] [-proxy ADDR,...] [-dns ADDR,...] [-transparent ADDR] | o3s-bridge connect HOST PORT [-sockets DIR] | o3s-bridge copy DIR")

func main() {
	os.Exit(realMain())
}

// realMain runs the command line until it ends or a signal arrives, and hands back the exit status.
func realMain() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Report a failure with a failing status
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "o3s-bridge:", err)
		return 1
	}
	return 0
}

// run carries out the command the arguments name.
func run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	// Turn away an empty command line
	if len(args) == 0 {
		return errUsage
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(errOut)
	sockets := fs.String("sockets", defaultSockets, "the folder that holds the host's sockets")
	proxyAddrs := fs.String("proxy", defaultProxy, "the addresses the proxy port listens on")
	dnsAddrs := fs.String("dns", defaultDNS, "the addresses the DNS port listens on")
	transparentAddr := fs.String("transparent", defaultTransparent, "the address the redirected connections arrive on")
	// Hand back flags that fail to parse
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	// Carry out the command the arguments name
	switch {
	case args[0] == "serve" && fs.NArg() == 0:
		return serve(ctx, *sockets, strings.Split(*proxyAddrs, ","), strings.Split(*dnsAddrs, ","), *transparentAddr, errOut)
	case args[0] == "connect" && fs.NArg() == 2:
		return cagebridge.Connect(ctx, filepath.Join(*sockets, "proxy.sock"), fs.Arg(0), fs.Arg(1), in, out)
	case args[0] == "copy" && fs.NArg() == 1:
		return selfcopy.Into(fs.Arg(0))
	}
	return errUsage
}

// serve waits for the host's sockets, then carries the proxy and DNS ports and the redirected connections to them until
// the context ends.
func serve(ctx context.Context, sockets string, proxyAddrs, dnsAddrs []string, transparentAddr string, errOut io.Writer) error {
	proxySock, dnsSock := filepath.Join(sockets, "proxy.sock"), filepath.Join(sockets, "dns.sock")
	// Hand back a wait the context ends first
	if err := cagebridge.WaitFor(ctx, proxySock, dnsSock); err != nil {
		return err
	}
	var lc net.ListenConfig
	var wg sync.WaitGroup
	defer wg.Wait()
	// Listen on each proxy address the system offers
	for _, addr := range proxyAddrs {
		l, err := lc.Listen(ctx, "tcp", addr)
		// Carry on past an address the system lacks, such as IPv6 loopback while IPv6 is off
		if err != nil {
			fmt.Fprintln(errOut, "o3s-bridge: proxy port skipped:", err)
			continue
		}
		wg.Go(func() { _ = cagebridge.Proxied(ctx, l, proxySock, cagebridge.Outside) })
	}
	tl, err := lc.Listen(ctx, "tcp", transparentAddr)
	// Hand back a port for redirected connections that fails to listen
	if err != nil {
		return err
	}
	wg.Go(func() { _ = cagebridge.Transparent(ctx, tl, proxySock, cagebridge.OriginalPort) })
	// Listen on each DNS address in turn, over UDP and TCP
	for _, addr := range dnsAddrs {
		pc, err := lc.ListenPacket(ctx, "udp", addr)
		// Hand back a DNS port that fails to listen
		if err != nil {
			return err
		}
		wg.Go(func() { _ = cagebridge.Datagrams(ctx, pc, dnsSock, cagebridge.ProxyName(proxyName, cagebridge.Facing)) })
		l, err := lc.Listen(ctx, "tcp", addr)
		// Hand back a DNS port that fails to listen over TCP
		if err != nil {
			return err
		}
		wg.Go(func() { _ = cagebridge.Stream(ctx, l, dnsSock) })
	}
	<-ctx.Done()
	return nil
}
