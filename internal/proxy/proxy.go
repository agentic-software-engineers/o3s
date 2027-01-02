// Package proxy is the allow-list proxy the cage reaches the internet through: it opens a tunnel or forwards plain web
// traffic to a host the allowlist holds on that port, and refuses every other before it reaches out.
package proxy

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// plainPort is the port plain web traffic takes when its address names none.
const plainPort = 80

// Timeouts that keep a slow or silent peer from holding the proxy.
const (
	dialTimeout   = 30 * time.Second
	headerTimeout = 30 * time.Second
	continueWait  = time.Second
	idleTimeout   = 90 * time.Second
)

// errBadTarget reports an address the proxy fails to read a host and port from.
var errBadTarget = errors.New("no host and port")

// Policy decides which hosts the cage may reach, and on which ports.
type Policy interface {
	// Rule hands back the allowlist's entry that lets the host through on the port over the network, tcp or udp, and
	// reports whether one does.
	Rule(network, host string, port int) (string, bool)
}

// Options are what the proxy works with.
type Options struct {
	// Policy decides which hosts the cage may reach.
	Policy Policy
	// Dial reaches an address the proxy checked, and a plain dialer does when it is left empty.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Resolver finds the addresses of a listed name, and the system's does when it is left empty.
	Resolver Resolver
	// Log takes the proxy's diagnostics, and nothing is logged when it is left empty.
	Log *slog.Logger
	// Audit records every decision the proxy takes, and nothing is recorded while it is left empty.
	Audit audit.Trail
	// CA signs the certificates the proxy shows the cage for a host whose secret it swaps in, and its absence keeps every
	// host sealed.
	CA *tls.Certificate
	// Roots are the CAs the proxy trusts a host's certificate by, and the system's when it is left empty.
	Roots *x509.CertPool
	// MarkerKey is the home's key, from which the marker the cage sends in place of each secret derives, and no marker
	// is swapped while it is left empty.
	MarkerKey string
	// Secrets hands back the secrets an allowlist entry binds, with where each goes and the rules it keeps to, and none
	// for an entry that binds none.
	Secrets func(rule string) []Secret
	// Pins hands back the hashes of the keys an allowlist entry takes its host by in place of the roots, and none for an
	// entry that trusts the roots.
	Pins func(rule string) [][sha256.Size]byte
	// SignIns hands back the home's sign-ins, whose endpoints the proxy answers and whose stand-ins it swaps.
	SignIns func() []SignIn
	// Grants keeps the real tokens of the home's sign-ins, and every sign-in stays sealed while it is left empty.
	Grants *grants.Keep
	// Scopes hears the scopes a host names in its answer to a request that carried one secret, by the secret's name, the
	// host and the value of the header that names them, and the proxy notes none while it is left empty.
	Scopes func(secret, host, header string)
}

// Proxy serves the cage's connections one by one, as the relay hands them over.
type Proxy struct {
	policy    Policy
	dial      func(ctx context.Context, network, addr string) (net.Conn, error)
	raw       func(ctx context.Context, network, addr string) (net.Conn, error)
	resolver  Resolver
	log       *slog.Logger
	audit     audit.Trail
	ctx       context.Context
	stop      context.CancelFunc
	conns     *handed
	srv       *http.Server
	fwd       *httputil.ReverseProxy
	markerKey string
	secrets   func(rule string) []Secret
	pins      func(rule string) [][sha256.Size]byte
	handlers  map[string]Handler
	certs     *certs
	pools     *pools
	declined  *declined
	exchanged *exchanges
	signIns   func() []SignIn
	grants    *grants.Keep
	scopes    func(secret, host, header string)
}

// New starts a proxy with the options.
func New(o Options) *Proxy {
	ctx, stop := context.WithCancel(context.Background())
	p := &Proxy{policy: o.Policy, raw: o.Dial, resolver: o.Resolver, log: o.Log, audit: o.Audit, ctx: ctx, stop: stop, conns: newHanded(), markerKey: o.MarkerKey, secrets: o.Secrets, pins: o.Pins, declined: newDeclined(time.Now), exchanged: newExchanges(time.Now), signIns: o.SignIns, grants: o.Grants, scopes: o.Scopes}
	// Reach hosts directly when no dial is given
	if p.raw == nil {
		d := &net.Dialer{Timeout: dialTimeout}
		p.raw = d.DialContext
	}
	// Ask the system's resolver when no resolver is given
	if p.resolver == nil {
		p.resolver = net.DefaultResolver
	}
	p.dial = p.reach
	p.handlers = map[string]Handler{config.HTTPS: httpsHandler{}}
	// Drop the log when none is given
	if p.log == nil {
		p.log = slog.New(slog.DiscardHandler)
	}
	p.pools = &pools{
		plain: &http.Transport{
			DialContext:           p.dial,
			ExpectContinueTimeout: continueWait,
			IdleConnTimeout:       idleTimeout,
		},
		pins:    p.pinsOf,
		byEntry: map[string]*pool{},
	}
	p.fwd = &httputil.ReverseProxy{
		Rewrite:      rewrite,
		Transport:    plainByEntry{pools: p.pools},
		ErrorHandler: p.unreachable,
	}
	p.srv = &http.Server{
		Handler:           p,
		ReadHeaderTimeout: headerTimeout,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ErrorLog:          slog.NewLogLogger(p.log.Handler(), slog.LevelDebug),
	}
	// Open the traffic of a host with a secret only where a CA can sign for it
	if o.CA != nil {
		p.certs = newCerts(o.CA)
	}
	p.pools.secure = &http.Transport{
		DialContext:           p.dial,
		TLSClientConfig:       &tls.Config{RootCAs: o.Roots, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:     true,
		ExpectContinueTimeout: continueWait,
		IdleConnTimeout:       idleTimeout,
	}
	// Carry an upgrade, such as a WebSocket, over HTTP/1.1, the one version that switches protocols
	p.pools.upgrade = &http.Transport{
		DialContext:     p.dial,
		TLSClientConfig: &tls.Config{RootCAs: o.Roots, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}},
		TLSNextProto:    map[string]func(string, *tls.Conn) http.RoundTripper{},
		IdleConnTimeout: idleTimeout,
	}
	go func() { _ = p.srv.Serve(p.conns) }()
	return p
}

// Handle serves one connection from the cage until it ends, the context ends or the proxy closes.
func (p *Proxy) Handle(ctx context.Context, c net.Conn) {
	h := &held{Conn: c, closed: make(chan struct{})}
	// Hand the connection to the server, unless the proxy or the context ends first
	select {
	case p.conns.ch <- h:
	case <-p.ctx.Done():
		return
	case <-ctx.Done():
		return
	}
	// Wait for the server to finish with the connection
	select {
	case <-h.closed:
	case <-p.ctx.Done():
	case <-ctx.Done():
	}
}

// Close stops the proxy and ends every connection it serves.
func (p *Proxy) Close() error {
	p.stop()
	p.pools.closeIdle()
	return p.srv.Close()
}

// ServeHTTP opens a tunnel for a CONNECT, carries datagrams for a connect-udp upgrade, and forwards every other request.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Open a tunnel where the cage asks for one
	if r.Method == http.MethodConnect {
		p.tunnel(w, r)
		return
	}
	// Carry datagrams where the cage asks for UDP
	if asksForDatagrams(r) {
		p.datagrams(w, r)
		return
	}
	p.forward(w, r)
}

// tunnel connects the cage to a listed host and carries bytes both ways until both sides finish.
func (p *Proxy) tunnel(w http.ResponseWriter, r *http.Request) {
	host, port, err := target(r.Host, 0)
	// Turn away a tunnel that names no host and port
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	source := r.Header.Get(relay.SourceHeader)
	rule, ok := p.rule("tcp", host, port)
	// Turn away a host outside the policy
	if !ok {
		v := audit.Listed(rule, ok)
		p.audit.Connect(source, "tcp", host, port, "", v)
		refuse(w, v, host, port)
		return
	}
	// Open the traffic of a host whose entry carries a secret the proxy swaps in, once its addresses lead outward, apart
	// from a source whose client turned the proxy's certificate for the host down
	if (len(p.secretsOf(rule)) > 0 || p.signInHost(host, port)) && !p.declined.has(source, host) {
		// Turn away a host whose addresses lead inward or stay unknown
		if _, err := p.outward(r.Context(), host, rule); err != nil {
			p.audit.Connect(source, "tcp", host, port, "", failed(rule, err))
			p.unreachable(w, r, err)
			return
		}
		p.audit.Connect(source, "tcp", host, port, "", audit.Listed(rule, true))
		p.intercept(w, tunnelTo{host: host, port: port, rule: rule, source: source})
		return
	}
	up, addr, err := p.open(r.Context(), "tcp", host, strconv.Itoa(port), rule)
	// Report a listed host whose addresses lead inward or lie out of reach
	if err != nil {
		p.audit.Connect(source, "tcp", host, port, "", failed(rule, err))
		p.unreachable(w, r, err)
		return
	}
	p.audit.Connect(source, "tcp", host, port, addr.String(), audit.Listed(rule, true))
	defer up.Close()
	c, rw, err := http.NewResponseController(w).Hijack()
	// Give up on a connection the server keeps to itself
	if err != nil {
		return
	}
	defer c.Close()
	stop := context.AfterFunc(p.ctx, func() { _ = c.Close(); _ = up.Close() })
	defer stop()
	_, _ = rw.WriteString("HTTP/1.1 200 Connection established\r\n\r\n")
	// Stop when the cage is gone before the tunnel opens
	if err := rw.Flush(); err != nil {
		return
	}
	var wg sync.WaitGroup
	wg.Go(func() { carry(up, rw.Reader) })
	carry(c, up)
	wg.Wait()
}

// forward sends a plain request to a listed host and its answer back.
func (p *Proxy) forward(w http.ResponseWriter, r *http.Request) {
	host, port, err := target(r.URL.Host, plainPort)
	// Turn away a request meant for a server rather than a proxy, or for a scheme other than plain web traffic
	if r.URL.Scheme != "http" || err != nil {
		http.Error(w, "a proxy request names its http:// host", http.StatusBadRequest)
		return
	}
	rule, ok := p.rule("tcp", host, port)
	// Turn away a host outside the policy
	if !ok {
		v := audit.Listed(rule, ok)
		p.audit.Request("", r.Method, urlOf(r, host, port), v, nil)
		refuse(w, v, host, port)
		return
	}
	// Turn away a host whose addresses lead inward
	if _, err := p.outward(r.Context(), host, rule); errors.Is(err, errInward) {
		p.audit.Request("", r.Method, urlOf(r, host, port), audit.Denied(audit.Inward), nil)
		p.unreachable(w, r, err)
		return
	}
	p.audit.Request("", r.Method, urlOf(r, host, port), audit.Listed(rule, true), nil)
	p.fwd.ServeHTTP(w, decided(r, rule))
}

// failed is the verdict on a host the entry let through that the proxy failed to reach: turned away where its
// addresses lead inward, and let through yet unreached otherwise.
func failed(rule string, err error) audit.Verdict {
	// Turn away a host whose addresses lead inward
	if errors.Is(err, errInward) {
		return audit.Denied(audit.Inward)
	}
	return audit.Unreached(rule)
}

// rule hands back the policy's entry that lets the host through on the port over the network, and reports whether one
// does.
func (p *Proxy) rule(network, host string, port int) (string, bool) {
	// Refuse every host while the proxy waits for its policy
	if p.policy == nil {
		return "", false
	}
	return p.policy.Rule(network, host, port)
}

// refuse answers a request for a host outside the allowlist on the port, naming the verdict.
func refuse(w http.ResponseWriter, v audit.Verdict, host string, port int) {
	deny(w, v, http.StatusForbidden, fmt.Sprintf("o3s refused %s, which the allowlist does not hold", net.JoinHostPort(host, strconv.Itoa(port))))
}

// deny answers an ask the verdict turns away with the status and the text, and names the verdict as the audit
// records it.
func deny(w http.ResponseWriter, v audit.Verdict, status int, text string) {
	nameVerdict(w, v)
	http.Error(w, text, status)
}

// nameVerdict puts the verdict on an answer as the audit records it, for an answer the protocol shapes itself.
func nameVerdict(w http.ResponseWriter, v audit.Verdict) {
	w.Header().Set(refusal.Header, v.Name())
}

// urlOf is where a request goes as an event names it, its query left out.
func urlOf(r *http.Request, host string, port int) audit.URL {
	path := r.URL.Path
	// Name the root for a request that leaves its path empty
	if path == "" {
		path = "/"
	}
	scheme := r.URL.Scheme
	// Name the scheme of a request inside a tunnel, which leaves it empty
	if scheme == "" {
		scheme = "https"
	}
	return audit.URL{Hostname: host, Path: path, Port: port, Scheme: scheme}
}

// unreachable reports a listed host out of the proxy's reach.
func (p *Proxy) unreachable(w http.ResponseWriter, r *http.Request, err error) {
	v := failed("", err)
	// Refuse a host whose address leads inward, as the policy would
	if !v.Allowed {
		deny(w, v, http.StatusForbidden, "o3s refused "+r.Host+", whose address leads inward")
		return
	}
	p.log.Warn("unreachable", "host", r.Host, "err", err)
	deny(w, v, http.StatusBadGateway, "o3s failed to reach "+r.Host)
}

// rewrite sends a forwarded request to the host and port its address names, spelled as the policy checked them.
func rewrite(pr *httputil.ProxyRequest) {
	host, port, _ := target(pr.In.URL.Host, plainPort)
	pr.Out.URL.Host = net.JoinHostPort(host, strconv.Itoa(port))
}

// target reads the host and port from an address, with the port it falls back to where the address names none, and
// spells the host as the allowlist does.
func target(addr string, fallback int) (string, int, error) {
	host, portText, err := net.SplitHostPort(addr)
	// Take the whole address as the host where it names no port and a port to fall back to is known
	if err != nil && fallback != 0 {
		host, portText, err = addr, strconv.Itoa(fallback), nil
	}
	// Turn away an address with no port to fall back to
	if err != nil {
		return "", 0, fmt.Errorf("%w in %q", errBadTarget, addr)
	}
	port, err := strconv.Atoi(portText)
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	// Turn away a port outside the valid range, or an empty host
	if err != nil || port < 1 || port > 65535 || host == "" {
		return "", 0, fmt.Errorf("%w in %q", errBadTarget, addr)
	}
	return host, port, nil
}

// closeWriter is a connection that can end its writing side alone.
type closeWriter interface {
	CloseWrite() error
}

// carry copies one direction to its end, then ends the writing side alone where the connection allows it, and the
// whole connection otherwise.
func carry(dst net.Conn, src io.Reader) {
	_, _ = io.Copy(dst, src)
	// Pass the end on as a half-close where the connection allows it
	if cw, ok := dst.(closeWriter); ok && cw.CloseWrite() == nil {
		return
	}
	_ = dst.Close()
}

// held is a connection the server serves, which tells Handle once the server closes it.
type held struct {
	net.Conn
	closed chan struct{}
	once   sync.Once
}

// Close closes the connection and tells Handle it is done.
func (h *held) Close() error {
	h.once.Do(func() { close(h.closed) })
	return h.Conn.Close()
}

// CloseWrite ends the writing side alone where the connection beneath allows it.
func (h *held) CloseWrite() error {
	// Pass the half-close on where the connection beneath has one
	if cw, ok := h.Conn.(closeWriter); ok {
		return cw.CloseWrite()
	}
	return errors.ErrUnsupported
}

// handed is the listener the server takes the relay's connections from.
type handed struct {
	ch   chan net.Conn
	done chan struct{}
	once sync.Once
}

// newHanded makes a listener with no connection handed over yet.
func newHanded() *handed {
	return &handed{ch: make(chan net.Conn), done: make(chan struct{})}
}

// Accept waits for the next connection Handle hands over.
func (l *handed) Accept() (net.Conn, error) {
	// Wait for a connection, unless the listener closes first
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

// Close stops the listener taking connections.
func (l *handed) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

// Addr names the listener, which has no address of its own.
func (l *handed) Addr() net.Addr {
	return handedAddr{}
}

// handedAddr is the address of a listener that takes connections in memory.
type handedAddr struct{}

// Network names the kind of address.
func (handedAddr) Network() string { return "relay" }

// String names the address.
func (handedAddr) String() string { return "relay" }
