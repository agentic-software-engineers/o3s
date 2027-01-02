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
	"time"

	"golang.org/x/net/http/httpguts"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/tokenscopes"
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

// under is the tunnel as the request inside it goes out, by the entry its decision took.
func (t tunnelTo) under(r *http.Request) tunnelTo {
	// Keep the tunnel's entry for a request no decision marked
	if r == nil {
		return t
	}
	// Take the entry the request's decision took
	if rule, ok := ruleOf(r.Context()); ok {
		t.rule = rule
	}
	return t
}

// injector serves the requests inside one host's tunnel: it reads the host's bindings at every request, swaps in the
// secrets each request's bindings allow, turns away a request that carries a marker its binding forbids, and masks
// every secret in what comes back. It decides each request on its own, so a request the allowlist no longer lets
// through is refused and one another entry lets through goes out by that entry, and a binding narrowed or taken off
// reaches the next request on an open connection. It hands back what lets go of the connections the tunnel's own
// transports keep.
func (p *Proxy) injector(t tunnelTo) (http.Handler, func()) {
	addr := net.JoinHostPort(t.host, strconv.Itoa(t.port))
	transports := p.tunnelTransports()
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
			t := t.under(resp.Request)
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
			p.noteScopes(resp, t.host)
			secs := bindingsOf(resp.Request)
			return p.mask(resp, t.host, func() [][]byte { return append(p.formsOf(t.rule, secs), p.signInForms(t, secs)...) })
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			t := t.under(r)
			// Name a host whose key its pins leave out by its own verdict, apart from a host out of reach
			if errors.Is(err, errUnpinned) {
				p.refuseUnpinned(w, r, t)
				return
			}
			p.unreachable(w, r, err)
		},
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
		rule, ok := p.rule("tcp", t.host, t.port)
		// Turn away a request the allowlist no longer lets through, as each request inside a tunnel is decided on its own
		if !ok {
			v := audit.Listed(rule, ok)
			p.audit.Request(t.source, r.Method, urlOf(r, t.host, t.port), v, nil)
			refuse(w, v, t.host, t.port)
			return
		}
		t := t
		t.rule = rule
		secs := ofProtocol(p.secretsOf(t.rule), config.HTTPS)
		r = withBindings(decided(r, t.rule), secs)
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
		// Mark a request that carried one secret alone, so the scopes its answer names are the secret's
		if len(names) == 1 && len(si.names) == 0 {
			r = r.WithContext(context.WithValue(r.Context(), scopedKey{}, names[0]))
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

// tunnelTransports carries a tunnel's requests to the host over the transports of the entry each request's decision
// took, and of the bindings of each request: the entry's own, or ones that show the client certificate a binding
// holds. It keeps one transport per entry and certificate and no session cache, so a TLS session stays with the
// identity that opened it.
type tunnelTransports struct {
	pools *pools

	mu     sync.Mutex
	byCert map[certKey]http.RoundTripper
	opened []*http.Transport
}

// certKey names the transports that show one certificate over one entry's transports.
type certKey struct {
	pool *pool
	cert string
}

// tunnelTransports makes the transports of one tunnel, over the transports of each entry its requests go out by.
func (p *Proxy) tunnelTransports() *tunnelTransports {
	return &tunnelTransports{pools: p.pools, byCert: map[certKey]http.RoundTripper{}}
}

// RoundTrip sends the request over the transport its entry and bindings call for, and refuses one no decision let
// through.
func (tt *tunnelTransports) RoundTrip(r *http.Request) (*http.Response, error) {
	rule, ok := ruleOf(r.Context())
	// Refuse a request no decision let through
	if !ok {
		return nil, errUndecided
	}
	return tt.transportFor(tt.pools.of(rule), bindingsOf(r)).RoundTrip(r)
}

// transportFor hands back the transport for the bindings over the entry's transports. A binding shown as the client
// certificate gets transports of its own that show it, and a secret that holds no certificate with its key fails every
// request, naming the secret.
func (tt *tunnelTransports) transportFor(pl *pool, secs []Secret) http.RoundTripper {
	i := slices.IndexFunc(secs, func(sec Secret) bool { return slices.Contains(sec.Sites, Cert) })
	// Take the entry's own transports while every secret goes into requests
	if i < 0 {
		return upgrading{plain: pl.secure, upgrade: pl.upgrade}
	}
	sec := secs[i]
	key := certKey{pool: pl, cert: sec.Value}
	tt.mu.Lock()
	defer tt.mu.Unlock()
	// Reuse the transports that show this certificate
	if rt, ok := tt.byCert[key]; ok {
		return rt
	}
	pair, err := tls.X509KeyPair([]byte(sec.Value), []byte(sec.Value))
	// Fail every request of a secret that holds no certificate with its key
	if err != nil {
		return failing{err: fmt.Errorf("secret %s holds no client certificate with its key: %w", sec.Name, err)}
	}
	plain, upgrade := pl.secure.Clone(), pl.upgrade.Clone()
	plain.TLSClientConfig.Certificates = []tls.Certificate{pair}
	upgrade.TLSClientConfig.Certificates = []tls.Certificate{pair}
	rt := upgrading{plain: plain, upgrade: upgrade}
	tt.byCert[key] = rt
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

// CloseWrite ends the writing side alone where the connection beneath allows it.
func (b *buffered) CloseWrite() error {
	// Pass the half-close on where the connection beneath has one
	if cw, ok := b.Conn.(closeWriter); ok {
		return cw.CloseWrite()
	}
	return errors.ErrUnsupported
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

// CloseWrite ends the writing side alone where the connection beneath allows it.
func (o *owned) CloseWrite() error {
	// Pass the half-close on where the connection beneath has one
	if cw, ok := o.Conn.(closeWriter); ok {
		return cw.CloseWrite()
	}
	return errors.ErrUnsupported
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

// scopedKey marks a request that carried one secret alone with the secret's name.
type scopedKey struct{}

// noteScopes hands on the scopes the host names in its answer to a request that carried one secret alone, where the
// proxy hears of scopes and the answer names any.
func (p *Proxy) noteScopes(resp *http.Response, host string) {
	secret, _ := resp.Request.Context().Value(scopedKey{}).(string)
	header := resp.Header.Get(tokenscopes.Header)
	// Hand on the scopes of a request that carried one secret, where the answer names any
	if p.scopes != nil && secret != "" && header != "" {
		p.scopes(secret, host, header)
	}
}
