package cagebridge

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"
	"sync"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// maxRequestLine bounds the first line of a request the bridge reads to find a tunnel's source.
const maxRequestLine = 8 << 10

// addressOf names the asker's address, the source of a connection the packet filter redirected from a container.
func addressOf(c net.Conn) string {
	tcp, ok := c.RemoteAddr().(*net.TCPAddr)
	// Hand back an empty source for an asker over another transport
	if !ok {
		return ""
	}
	return tcp.IP.String()
}

// Outside names the source of a connection that comes from a container inside the cage: the asker's address off the
// loopback, and empty for the cage's own tools on it.
func Outside(c net.Conn) string {
	source := addressOf(c)
	// Read an asker on the loopback as the cage itself
	if ip := net.ParseIP(source); ip == nil || ip.IsLoopback() {
		return ""
	}
	return source
}

// sourceLine is the header line that names a tunnel's source, and empty for the cage's own tools.
func sourceLine(source string) string {
	// Keep the tunnel of the cage's own tools as it is
	if source == "" {
		return ""
	}
	return relay.SourceHeader + ": " + source + "\r\n"
}

// Proxied carries every connection the listener takes to the proxy socket and back, until the context ends, and names
// the source from reads in the tunnels it asks for, so the proxy tells the containers inside the cage apart.
func Proxied(ctx context.Context, l net.Listener, sock string, from func(net.Conn) string) error {
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	// Take connections until the listener closes
	for {
		c, err := l.Accept()
		// Report a clean stop once the context ends, and any other failure as it is
		if err != nil {
			// Stop cleanly once the context ends
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		wg.Go(func() { carrySourced(ctx, c, sock, from(c)) })
	}
}

// carrySourced pipes one connection to the socket, adding the source after the first line of a tunnel it asks for,
// until both directions end, or the context ends.
func carrySourced(ctx context.Context, c net.Conn, sock, source string) {
	// Carry a connection from the cage itself as it is
	if source == "" {
		carry(ctx, c, sock)
		return
	}
	defer c.Close()
	r := bufio.NewReaderSize(c, maxRequestLine)
	line, err := r.ReadSlice('\n')
	// Drop a connection whose first line fails to arrive
	if err != nil {
		return
	}
	head := string(line)
	// Name the source in a tunnel the connection asks for
	if strings.HasPrefix(head, "CONNECT ") {
		head += sourceLine(source)
	}
	var d net.Dialer
	up, err := d.DialContext(ctx, "unix", sock)
	// Drop a connection whose socket stays out of reach
	if err != nil {
		return
	}
	defer up.Close()
	stop := context.AfterFunc(ctx, func() { _ = c.Close(); _ = up.Close() })
	defer stop()
	relay.Pipe(&replayed{Conn: c, r: io.MultiReader(strings.NewReader(head), r)}, up)
}
