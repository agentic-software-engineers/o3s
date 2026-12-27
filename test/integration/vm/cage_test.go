//go:build integration && (linux || darwin || windows)

package vm_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/dnswire"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/service"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// cageSockets is the folder in the VM where the guest's forward offers the cage its sockets.
const cageSockets = "/run/o3s-cage"

// resolver answers every name with the fixture's address.
type resolver struct{}

// LookupNetIP answers with the fixture's address.
func (resolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr(fixture.Address)}, nil
}

// nameservers is the upstream list, the test's own nameserver alone.
type nameservers []string

// Nameservers hands back the list.
func (n nameservers) Nameservers() ([]string, error) { return n, nil }

// portTries is how many fresh ports the nameserver tries before it gives up.
const portTries = 8

// errEndedEarly is how background work ends when it stops without returning.
var errEndedEarly = errors.New("the work ended without returning")

// onePort opens a TCP listener on a loopback port the system picks, which steers clear of the TCP ranges the system
// keeps for itself, and a UDP socket on the same port, moving on to a fresh port when the system refuses either, and
// hands back both or the last refusal once the tries run out.
func onePort(datagram func(string) (net.PacketConn, error), stream func(string) (net.Listener, error)) (net.PacketConn, net.Listener, error) {
	var err error
	// Try fresh ports until both kinds open on one of them
	for range portTries {
		var l net.Listener
		l, err = stream(net.JoinHostPort(fixture.LoopbackAddress, "0"))
		// Move on when the system refuses a TCP port
		if err != nil {
			continue
		}
		var pc net.PacketConn
		pc, err = datagram(l.Addr().String())
		// Hand back both once the port opens for UDP as well
		if err == nil {
			return pc, l, nil
		}
		_ = l.Close()
	}
	return nil, nil, fmt.Errorf("a port for TCP and UDP after %d tries: %w", portTries, err)
}

// inBackground runs the work on a goroutine of its own and hands back what stops it, which cancels the work, waits
// for its end and hands back how it ended, the early end included.
func inBackground(work func(context.Context) error) func() error {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		err := errEndedEarly
		defer func() { done <- err }()
		err = work(ctx)
	}()
	var once sync.Once
	var err error
	return func() error {
		once.Do(func() {
			cancel()
			err = <-done
		})
		return err
	}
}

// aNameserver serves DNS over UDP and TCP on one port for the test's lifetime, as a host's nameserver does, answering
// every address query with the fixture's address, and hands back its address.
func aNameserver(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	pc, l, err := onePort(
		func(addr string) (net.PacketConn, error) { return lc.ListenPacket(t.Context(), "udp", addr) },
		func(addr string) (net.Listener, error) { return lc.Listen(t.Context(), "tcp", addr) })
	// Stop when no port opens for both kinds
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		// Answer every connection until the listener closes
		for {
			c, err := l.Accept()
			// Stop once the listener closes
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				q, err := dnswire.ReadFrame(c)
				// Answer a query that arrives and parses
				if a, ok := addressAnswer(q); err == nil && ok {
					_ = dnswire.WriteFrame(c, a)
				}
			}()
		}
	}()
	go func() {
		buf := make([]byte, 65535)
		// Answer every datagram until the socket closes
		for {
			n, from, err := pc.ReadFrom(buf)
			// Stop once the socket closes
			if err != nil {
				return
			}
			// Answer a query that parses
			if a, ok := addressAnswer(buf[:n]); ok {
				_, _ = pc.WriteTo(a, from)
			}
		}
	}()
	return l.Addr().String()
}

// addressAnswer answers a query for one name with the fixture's address, and reports whether the query parsed.
func addressAnswer(q []byte) ([]byte, bool) {
	var m dnsmessage.Message
	// Leave a query that fails to parse
	if m.Unpack(q) != nil || len(m.Questions) != 1 {
		return nil, false
	}
	m.Response = true
	m.Answers = []dnsmessage.Resource{{
		Header: dnsmessage.ResourceHeader{Name: m.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
		Body:   &dnsmessage.AResource{A: netip.MustParseAddr(fixture.Address).As4()},
	}}
	a, err := m.Pack()
	return a, err == nil
}

// servingTheCage serves the VM's cage and its builds from the host over its vsock, allowing the fixture's host to the
// cage and the other host to the builds, sending their traffic to a server of the test's own, and hands back what stops
// the service, which the test's end also calls.
func servingTheCage(t *testing.T, v relay.VsockHost) func() {
	t.Helper()
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, fixture.Reply)
	}))
	t.Cleanup(upstream.Close)
	echo := echoing(t)
	dir := t.TempDir()
	c := config.New()
	// Stop when the allowlist refuses the fixture's host
	if _, err := c.Allow(config.Change{Name: fixture.Host, Ports: []int{fixture.Port}}); err != nil {
		t.Fatalf("Setup: Allow = %v", err)
	}
	// Stop when the allowlist refuses the builds' host
	if _, err := c.Allow(config.Change{Name: fixture.OtherHost, Ports: []int{fixture.Port}, Phase: config.Build}); err != nil {
		t.Fatalf("Setup: Allow = %v", err)
	}
	// Open the builds' host to datagrams as well
	for i := range c.Hosts {
		c.Hosts[i].UDP = c.Hosts[i].Name == fixture.OtherHost
	}
	// Stop when the allowlist stays unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}
	ca, _ := certtest.CA(t)
	caFile := filepath.Join(dir, "ca.pem")
	_ = os.WriteFile(caFile, certtest.PEM(t, ca), 0o600)
	upstreamDNS := aNameserver(t)
	stop := inBackground(func(ctx context.Context) error {
		return service.Serve(ctx, service.Options{
			Live:      service.NewLive(service.Files{Config: filepath.Join(dir, config.File), Secrets: filepath.Join(dir, "secrets.env"), Grants: filepath.Join(dir, "state", grants.File)}, slog.New(slog.DiscardHandler)),
			CA:        caFile,
			MarkerKey: fixture.MarkerKey,
			Transport: v,
			Build:     v,
			Log:       slog.New(slog.DiscardHandler),
			Resolver:  resolver{},
			Upstream:  nameservers{upstreamDNS},
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				var d net.Dialer
				// Send datagrams to the test's echo
				if network == "udp" {
					return d.DialContext(ctx, network, echo)
				}
				return d.DialContext(ctx, network, upstream.Listener.Addr().String())
			},
		})
	})
	var once sync.Once
	stopped := func() {
		once.Do(func() {
			// Report a host service that fails to stop cleanly
			if err := stop(); err != nil {
				t.Errorf("the host service = %v, want a clean stop", err)
			}
		})
	}
	t.Cleanup(stopped)
	return stopped
}

// throughTheProxy asks for the host from inside the VM through the cage's proxy socket, and hands back what came back.
func throughTheProxy(t *testing.T, d vm.Driver, name, host string) (string, error) {
	t.Helper()
	return throughSocket(t, d, name, path.Join(cageSockets, relay.SocketName(relay.Proxy)), host)
}

// captured asks for the URL from inside the VM with no proxy named, as an image build does, so the VM's capture
// carries the lookup and the flow to the host, and hands back what came back.
func captured(t *testing.T, d vm.Driver, name, url string) (string, error) {
	t.Helper()
	return guest(t, d, name, "curl", "-sSk", "--max-time", "20", url)
}

// betweenContainers serves TCP from one container of the cage's image and reaches it from a second container on
// the same network, as a build that runs a service beside its tests does, so the flow keeps its own route past the
// capture, and hands back what the second container printed.
func betweenContainers(t *testing.T, d vm.Driver, name string) (string, error) {
	t.Helper()
	script := fmt.Sprintf(`image=$(grep -m1 -F '%[1]s:' /usr/lib/o3s/images.ref | sed 's/@.*//')
docker network create between >/dev/null || exit 1
trap 'docker rm -f server >/dev/null 2>&1; docker network rm between >/dev/null 2>&1' EXIT
docker run -d --name server --network between --entrypoint sh "${image}" -c 'git init -q --bare /tmp/served.git && exec git daemon --export-all --base-path=/tmp --listen=0.0.0.0 --port=%[2]d' >/dev/null || exit 1
docker run --rm --network between --entrypoint sh "${image}" -c 'for try in 1 2 3 4 5 6 7 8 9 10; do git ls-remote git://server:%[2]d/served.git && echo served && exit 0; sleep 1; done; exit 1'`,
		release.CageImage, fixture.ServerPort)
	return guest(t, d, name, "sh", "-c", script)
}

// echoing is a UDP server that sends every datagram back, and hands back its address.
func echoing(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	// Stop when the server fails to listen
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		b := make([]byte, 1500)
		// Send every datagram back until the server closes
		for {
			n, from, err := pc.ReadFrom(b)
			// Stop once the server closes
			if err != nil {
				return
			}
			_, _ = pc.WriteTo(b[:n], from)
		}
	}()
	return pc.LocalAddr().String()
}

// datagrams sends the message to the builds' host over UDP twice on one socket, from the VM itself and from a
// container of the cage's image, so the capture carries each flow to the host as datagrams, and hands back what came
// back to both.
func datagrams(t *testing.T, d vm.Driver, name string) (string, error) {
	t.Helper()
	client := fmt.Sprintf(`exec 3<>/dev/udp/%[1]s/%[2]d && for try in 1 2; do printf '%%s\n' '%[3]s' >&3 && timeout 10 head -n 1 <&3 || exit 1; done`, fixture.OtherHost, fixture.Port, fixture.Message)
	script := fmt.Sprintf(`image=$(grep -m1 -F '%[1]s:' /usr/lib/o3s/images.ref | sed 's/@.*//')
bash -c %[2]s && docker run --rm --entrypoint bash "${image}" -c %[2]s`, release.CageImage, shellQuote(client))
	return guest(t, d, name, "sh", "-c", script)
}

// shellQuote quotes a script as one word of a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// throughSocket asks for the host from inside the VM through the proxy socket at the path, and hands back what came
// back.
func throughSocket(t *testing.T, d vm.Driver, name, socket, host string) (string, error) {
	t.Helper()
	script := fmt.Sprintf(`socat TCP-LISTEN:3128,bind=127.0.0.1,reuseaddr,fork UNIX-CONNECT:%s 2>/dev/null & bridge=$!
sleep 1
curl -sSk --max-time 20 -x http://127.0.0.1:3128 https://%s/
status=$?
kill $bridge
exit $status`, socket, host)
	return guest(t, d, name, "sh", "-c", script)
}

// resolving asks the cage's dns socket inside the VM for the name, and hands back the answer's code.
func resolving(t *testing.T, d vm.Driver, name, host string) (dnsmessage.RCode, error) {
	t.Helper()
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: 7, RecursionDesired: true})
	_ = b.StartQuestions()
	_ = b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(host + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET})
	q, _ := b.Finish()
	framed, err := frame(q)
	// Hand back a query too long to frame
	if err != nil {
		return 0, err
	}
	var out, errs bytes.Buffer
	in := bytes.NewReader(framed)
	// Hand back a query the socket leaves unanswered
	if err := d.Exec(t.Context(), name, in, &out, &errs, "socat", "-t", "5", "-", "UNIX-CONNECT:"+cageSockets+"/dns.sock"); err != nil {
		return 0, fmt.Errorf("%w: %s", err, errs.String())
	}
	a := out.Bytes()
	// Hand back an answer shorter than its frame
	if len(a) < 2 || len(a) < 2+int(binary.BigEndian.Uint16(a)) {
		return 0, fmt.Errorf("an answer of %d bytes", len(a))
	}
	var p dnsmessage.Parser
	h, err := p.Start(a[2:])
	return h.RCode, err
}

// frame puts a query behind the two-byte length a stream of queries carries.
func frame(q []byte) ([]byte, error) {
	size := len(q)
	// Turn away a query longer than its two-byte length carries
	if size > math.MaxUint16 {
		return nil, fmt.Errorf("a query of %d bytes", size)
	}
	return append(binary.BigEndian.AppendUint16(nil, uint16(size)), q...), nil
}
