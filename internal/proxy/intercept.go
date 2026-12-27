package proxy

import (
	"bufio"
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/http/httpguts"

	"github.com/agentic-software-engineers/o3s/internal/audit"
)

// Backdate is how far back the proxy's CA and every certificate it signs start, so a cage whose clock runs behind takes
// them, and a certificate starts within its CA's time from the moment the CA exists.
const Backdate = 48 * time.Hour

// A host's certificate lasts about half a year, well inside what strict clients accept, and is signed afresh a day
// before it ends.
const (
	certLife  = 199 * 24 * time.Hour
	certRenew = 24 * time.Hour
)

// handshakeTimeout bounds the cage's TLS handshake with the proxy.
const handshakeTimeout = 30 * time.Second

// hangUpWindow is how soon after the handshake a client that asks for nothing hangs up when it turns the certificate
// down after the handshake.
const hangUpWindow = 5 * time.Second

// maxCommonName is the longest common name a certificate may carry.
const maxCommonName = 64

// errNoCA reports a CA that lacks its certificate.
var errNoCA = errors.New("no CA to sign with")

// secretsOf hands back the secrets the entry that let a host through binds, where the proxy can open the host's
// traffic.
func (p *Proxy) secretsOf(rule string) []Secret {
	// Keep the host sealed while the proxy lacks secrets or a CA
	if p.secrets == nil || p.certs == nil {
		return nil
	}
	secs := p.secrets(rule)
	values := make([]string, len(secs))
	// Take the value of every secret the entry binds
	for i, sec := range secs {
		values[i] = sec.Value
	}
	// Let go of the tokens bought with a secret the entry no longer binds
	p.exchanged.keep(rule, values)
	return secs
}

// tunnelTo is a tunnel the policy let through: its host and port, the entry that let it through, and the source that
// asked for it, empty for the cage's own tools.
type tunnelTo struct {
	host   string
	port   int
	rule   string
	source string
}

// intercept ends the cage's TLS at the proxy with a certificate for the host, swaps the secret into every request the
// cage sends inside, and sends it on to the host over TLS the proxy checks. A client inside the cage that turns the
// certificate down has its source noted, so its later tunnels to the host reach the host itself.
func (p *Proxy) intercept(w http.ResponseWriter, t tunnelTo) {
	host, source := t.host, t.source
	c, rw, err := http.NewResponseController(w).Hijack()
	// Give up when the server keeps the connection
	if err != nil {
		return
	}
	defer c.Close()
	_, _ = rw.WriteString("HTTP/1.1 200 Connection established\r\n\r\n")
	// Stop when the cage is gone before the tunnel opens
	if err := rw.Flush(); err != nil {
		return
	}
	own := &owned{Conn: &buffered{Conn: c, r: rw.Reader}, closed: make(chan struct{})}
	tc := tls.Server(own, &tls.Config{
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return p.certs.forHost(host) },
		NextProtos:     []string{"h2", "http/1.1"},
		MinVersion:     tls.VersionTLS12,
	})
	ctx, cancel := context.WithTimeout(p.ctx, handshakeTimeout)
	err = tc.HandshakeContext(ctx)
	cancel()
	// Stop when the TLS handshake fails, noting a source whose client turned the certificate down
	if err != nil {
		p.log.Warn("handshake", "host", host, "err", err)
		// Hand the source's later tunnels to the host itself
		if source != "" && turnedDown(err) {
			p.declined.add(source, host)
			p.log.Info("tunnel", "host", host, "source", source, "reason", "the client trusts other CAs")
		}
		return
	}
	shaken := time.Now()
	var asked atomic.Bool
	inject, closeIdle := p.injector(t)
	defer closeIdle()
	done := make(chan struct{})
	var once sync.Once
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked.Store(true)
			inject.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: headerTimeout,
		BaseContext:       func(net.Listener) context.Context { return p.ctx },
		ErrorLog:          p.srv.ErrorLog,
		ConnState: func(_ net.Conn, st http.ConnState) {
			// Tell the tunnel once the server is done with the cage's connection
			if st == http.StateClosed {
				once.Do(func() { close(done) })
			}
			// Tell the tunnel once a switch of protocols, which takes the connection over, closes it
			if st == http.StateHijacked {
				go func() {
					<-own.closed
					once.Do(func() { close(done) })
				}()
			}
		},
	}
	l := &single{c: tc, done: make(chan struct{})}
	go func() { _ = srv.Serve(l) }()
	stop := context.AfterFunc(p.ctx, func() { _ = srv.Close() })
	defer stop()
	<-done
	_ = l.Close()
	// Hand the source's later tunnels to the host itself where its client hung up right after the handshake, asking for
	// nothing, which is how a client that checks the certificate after the handshake turns it down
	if source != "" && !asked.Load() && time.Since(shaken) < hangUpWindow {
		p.declined.add(source, host)
		p.log.Info("tunnel", "host", host, "source", source, "reason", "the client hung up after the handshake")
	}
}

// injector serves the requests inside one host's tunnel: it reads the host's bindings at every request, swaps in the
// secrets each request's bindings allow, turns away a request that carries a marker its binding forbids, and masks
// every secret in what comes back. A binding narrowed or taken off reaches the next request on an open connection. It
// hands back what lets go of the connections the tunnel's own transports keep.
func (p *Proxy) injector(t tunnelTo) (http.Handler, func()) {
	addr := net.JoinHostPort(t.host, strconv.Itoa(t.port))
	transports := &tunnelTransports{p: p, byCert: map[string]http.RoundTripper{}}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "https"
			pr.Out.URL.Host = addr
			pr.Out.Host = pr.In.Host
			// Let the proxy pick the compression, so it reads every answer it masks
			pr.Out.Header.Del("Accept-Encoding")
		},
		Transport: transports,
		ModifyResponse: func(resp *http.Response) error {
			// Turn the answer to a sign-in's request into what the cage holds before it reads the answer
			if err := p.grant(resp, t); err != nil {
				p.log.Warn("unread sign-in answer", "host", t.host, "err", err)
				return err
			}
			// Keep the tokens the host hands back for the secret before the cage reads the answer
			if err := p.exchange(resp, t.rule); err != nil {
				p.log.Warn("unread exchange", "host", t.host, "err", err)
				p.refuseExchange(resp.Request, t, err)
				return err
			}
			secs := bindingsOf(resp.Request)
			return p.mask(resp, t.host, func() [][]byte { return append(p.formsOf(t.rule, secs), p.signInForms(t, secs)...) })
		},
		ErrorHandler: p.unreachable,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		named, _, err := target(r.Host, t.port)
		// Turn away a request for another host, keeping the secret with the host it belongs to
		if err != nil || named != t.host {
			v := audit.Denied(audit.Misdirected)
			p.audit.Request(t.source, r.Method, urlOf(r, cmp.Or(named, r.Host), t.port), v, nil)
			deny(w, v, http.StatusMisdirectedRequest, "o3s carries this tunnel to "+t.host+" alone")
			return
		}
		secs := p.secretsOf(t.rule)
		r = withBindings(r, secs)
		// Serve a request to a sign-in's endpoint on the host's own terms
		if p.atEndpoint(w, r, t, func(r *http.Request) { rp.ServeHTTP(w, r) }) {
			return
		}
		si := p.signIn(r, t, secs)
		// Turn away a request a sign-in cannot go with, before it leaves the proxy
		if si.refusal != nil {
			p.refuseSignIn(w, r, t, si.refusal)
			return
		}
		c, err := p.inject(r, t.rule, t.port, secs)
		// Turn away a request too large to carry the secret
		if err != nil {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		// Turn away a request that carries a marker its binding forbids, naming the rule, before it leaves the proxy
		if c.refused != "" {
			v := audit.Denied(c.refused)
			p.audit.Request(t.source, r.Method, urlOf(r, t.host, t.port), v, &audit.Injection{Secret: c.secret})
			deny(w, v, http.StatusForbidden, fmt.Sprintf("o3s keeps %s from this request to %s, as %s forbids it", c.secret, t.host, c.refused))
			return
		}
		// Turn away a stand-in the home cannot vouch for that stays in a header after every swap
		if refused := p.unvouchedIn(r, t.host, secs); refused != nil {
			p.refuseSignIn(w, r, t, refused)
			return
		}
		var in *audit.Injection
		names := slices.DeleteFunc(append(strings.Split(c.secret, ","), si.names...), func(n string) bool { return n == "" })
		// Name the secrets and sign-ins where the request carries one
		if len(names) > 0 {
			in = &audit.Injection{Secret: strings.Join(names, ","), Sites: append(c.sites, si.sites...)}
		}
		// Name the mode of a sign-in whose real token the cage sent
		if si.passthrough {
			in.Mode = audit.Passthrough
		}
		r = p.markKeys(r, t, si)
		// Mark a request a site carried a secret in, so the tokens its answer hands back stay on the host
		if c.buys {
			r = markCarried(r, c.bought)
		}
		p.audit.Request(t.source, r.Method, urlOf(r, t.host, t.port), audit.Listed(t.rule, true), in)
		rp.ServeHTTP(w, r)
	}), transports.closeIdle
}

// bindingsKey marks a request with the bindings the proxy read for it.
type bindingsKey struct{}

// withBindings notes on the request the bindings the proxy read for it, so its transport and its answer's masking
// follow the same bindings.
func withBindings(r *http.Request, secs []Secret) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), bindingsKey{}, secs))
}

// bindingsOf hands back the bindings the proxy read for a request.
func bindingsOf(r *http.Request) []Secret {
	// Read the bindings off a request the proxy saw alone
	if r == nil {
		return nil
	}
	secs, _ := r.Context().Value(bindingsKey{}).([]Secret)
	return secs
}

// formsOf lists the forms of every secret the bindings hold and of every token the entry holds for them now.
func (p *Proxy) formsOf(entry string, secs []Secret) [][]byte {
	var all [][]byte
	// Take the forms of each secret and of each of its live tokens
	for _, sec := range secs {
		all = append(all, secretForms(sec.Value)...)
		// Add the forms of one live token
		for _, token := range p.exchanged.tokens(entry, sec.Value) {
			all = append(all, secretForms(token)...)
		}
	}
	return all
}

// tunnelTransports carries a tunnel's requests to the host over the transport the bindings of each request call for:
// the proxy's own, or one that shows the client certificate a binding holds. It keeps one transport per certificate
// and no session cache, so a TLS session stays with the identity that opened it.
type tunnelTransports struct {
	p *Proxy

	mu     sync.Mutex
	byCert map[string]http.RoundTripper
	opened []*http.Transport
}

// RoundTrip sends the request over the transport its bindings call for.
func (tt *tunnelTransports) RoundTrip(r *http.Request) (*http.Response, error) {
	return tt.transportFor(bindingsOf(r)).RoundTrip(r)
}

// transportFor hands back the transport for the bindings. A binding shown as the client certificate gets transports of
// its own that show it, and a secret that holds no certificate with its key fails every request, naming the secret.
func (tt *tunnelTransports) transportFor(secs []Secret) http.RoundTripper {
	i := slices.IndexFunc(secs, func(sec Secret) bool { return slices.Contains(sec.Sites, Cert) })
	// Share the proxy's transports while every secret goes into requests
	if i < 0 {
		return upgrading{plain: tt.p.secure, upgrade: tt.p.upgrade}
	}
	sec := secs[i]
	tt.mu.Lock()
	defer tt.mu.Unlock()
	// Reuse the transports that show this certificate
	if rt, ok := tt.byCert[sec.Value]; ok {
		return rt
	}
	pair, err := tls.X509KeyPair([]byte(sec.Value), []byte(sec.Value))
	// Fail every request of a secret that holds no certificate with its key
	if err != nil {
		return failing{err: fmt.Errorf("secret %s holds no client certificate with its key: %w", sec.Name, err)}
	}
	plain, upgrade := tt.p.secure.Clone(), tt.p.upgrade.Clone()
	plain.TLSClientConfig.Certificates = []tls.Certificate{pair}
	upgrade.TLSClientConfig.Certificates = []tls.Certificate{pair}
	rt := upgrading{plain: plain, upgrade: upgrade}
	tt.byCert[sec.Value] = rt
	tt.opened = append(tt.opened, plain, upgrade)
	return rt
}

// closeIdle lets go of the connections the tunnel's own transports keep.
func (tt *tunnelTransports) closeIdle() {
	tt.mu.Lock()
	defer tt.mu.Unlock()
	// Let go of every transport the tunnel opened
	for _, t := range tt.opened {
		t.CloseIdleConnections()
	}
}

// failing fails every request with its error.
type failing struct {
	err error
}

// RoundTrip hands back the error.
func (f failing) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, f.err
}

// upgrading sends a request that switches protocols over the transport that keeps to HTTP/1.1, and every other over the
// plain one.
type upgrading struct {
	plain, upgrade http.RoundTripper
}

// RoundTrip sends the request over the transport its kind takes.
func (u upgrading) RoundTrip(r *http.Request) (*http.Response, error) {
	// Send a request that switches protocols over HTTP/1.1
	if httpguts.HeaderValuesContainsToken(r.Header["Connection"], "Upgrade") {
		return u.upgrade.RoundTrip(r)
	}
	return u.plain.RoundTrip(r)
}

// certs signs a certificate for each host the proxy opens, and keeps it until it nears its end.
type certs struct {
	ca  *tls.Certificate
	key *ecdsa.PrivateKey

	mu    sync.Mutex
	hosts map[string]*tls.Certificate
	err   error
}

// newCerts makes the signer for the CA, with one key every host's certificate shares.
func newCerts(ca *tls.Certificate) *certs {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	return &certs{ca: ca, key: key, hosts: map[string]*tls.Certificate{}, err: err}
}

// forHost hands back the host's certificate, signing a new one where none is kept or the kept one nears its end.
func (cs *certs) forHost(host string) (*tls.Certificate, error) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	// Hand back the failure to make the shared key
	if cs.err != nil {
		return nil, cs.err
	}
	// Hand back the kept certificate while it lasts
	if c, ok := cs.hosts[host]; ok && time.Until(c.Leaf.NotAfter) > certRenew {
		return c, nil
	}
	c, err := cs.sign(host)
	// Hand back a certificate that fails to sign
	if err != nil {
		return nil, err
	}
	cs.hosts[host] = c
	return c, nil
}

// sign makes the host's certificate: named for it, for servers alone, short-lived, and tied to the CA by its key.
func (cs *certs) sign(host string) (*tls.Certificate, error) {
	issuer := cs.ca.Leaf
	// Read the CA's certificate where it came unparsed
	if issuer == nil {
		// Turn away a CA that lacks its certificate
		if len(cs.ca.Certificate) == 0 {
			return nil, errNoCA
		}
		var err error
		issuer, err = x509.ParseCertificate(cs.ca.Certificate[0])
		// Hand back a CA certificate that fails to parse
		if err != nil {
			return nil, err
		}
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	// Hand back a serial that fails to draw
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		NotBefore:    now.Add(-Backdate),
		NotAfter:     now.Add(-Backdate + certLife),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	// Name the host by its address where it is one, and by its name otherwise
	if ip := net.ParseIP(host); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{host}
	}
	// Carry the host as common name too where it fits, for clients that still read it
	if len(host) < maxCommonName {
		tmpl.Subject = pkix.Name{CommonName: host}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, issuer, &cs.key.PublicKey, cs.ca.PrivateKey)
	// Hand back a certificate that fails to sign
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	// Hand back a certificate that fails to parse
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der, issuer.Raw}, PrivateKey: cs.key, Leaf: leaf}, nil
}

// buffered is a connection whose first bytes wait in a reader already.
type buffered struct {
	net.Conn
	r *bufio.Reader
}

// Read reads what the reader holds first, then the connection.
func (b *buffered) Read(p []byte) (int, error) {
	return b.r.Read(p)
}

// owned is the cage's connection beneath its TLS, which reports when whoever holds it closes it.
type owned struct {
	net.Conn
	once   sync.Once
	closed chan struct{}
}

// Close closes the connection and reports it.
func (o *owned) Close() error {
	err := o.Conn.Close()
	o.once.Do(func() { close(o.closed) })
	return err
}

// single is a listener that hands over one connection and then waits until it closes.
type single struct {
	c    net.Conn
	once sync.Once
	done chan struct{}
	shut sync.Once
}

// Accept hands over the connection the first time and waits for the close after.
func (l *single) Accept() (net.Conn, error) {
	var c net.Conn
	l.once.Do(func() { c = l.c })
	// Hand over the connection the first time
	if c != nil {
		return c, nil
	}
	<-l.done
	return nil, net.ErrClosed
}

// Close ends the wait.
func (l *single) Close() error {
	l.shut.Do(func() { close(l.done) })
	return nil
}

// Addr names the connection's own address.
func (l *single) Addr() net.Addr {
	return l.c.LocalAddr()
}
