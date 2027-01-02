package proxy

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// signInPort is the port a sign-in's endpoints take where their address names none.
const signInPort = 443

// refreshTimeout bounds a refresh the host makes for a request, so a token endpoint that stalls ends the request in
// time.
const refreshTimeout = 30 * time.Second

// exchangeFields are the fields of a token endpoint's request that carry a token to trade for another, as RFC 8693
// section 2.1 names them, and the one place the host puts a sign-in's real token in a body.
var exchangeFields = []string{"subject_token", "actor_token"}

// authHeaders are the headers a request carries its credentials in, which a stand-in the home cannot vouch for never
// leaves the proxy in.
var authHeaders = []string{"Authorization", "Proxy-Authorization"}

// SignIn is a sign-in of the home: its name, the token endpoint whose answers buy its grants, the endpoint that
// revokes them, the endpoints that mint a key from it, and whether its real tokens pass through to the cage.
type SignIn struct {
	Name        string
	Token       string
	Revoke      string
	Keys        []config.KeyEndpoint
	Passthrough bool
}

// endpoint is the kind of sign-in endpoint a request reaches.
type endpoint int

// The sign-in endpoints a request can reach.
const (
	noEndpoint endpoint = iota
	tokenEndpoint
	revokeEndpoint
)

// signInKey marks a request whose answer the sign-in's grants take.
type signInKey struct{}

// signInMark is what the answer to a sign-in's request turns into: a new grant bought at the token endpoint, the
// hashes of tokens that pass through, or the key a declared endpoint mints for a stand-in, in its declared field.
type signInMark struct {
	name        string
	exchange    grants.Exchange
	passthrough bool
	standIn     string
	field       string
}

// signInCarriage is what the sign-ins a host binds make of one request: the sign-ins it carries with the headers they
// went to, the first stand-in it swapped with the sign-in that issued it, or the refusal that turns it away.
type signInCarriage struct {
	names       []string
	sites       []string
	passthrough bool
	standIn     string
	signIn      string
	refusal     *signInRefusal
}

// signInRefusal turns a request away: the status, the rule an event names, the sign-in it is about, the text the cage
// reads, and whether the host was out of reach.
type signInRefusal struct {
	status int
	rule   string
	secret string
	text   string
	// unreached marks a request the host let through whose sign-in failed to refresh for now.
	unreached bool
}

// signInsOf hands back the home's sign-ins, none while the proxy keeps no grants or cannot open a host's traffic.
func (p *Proxy) signInsOf() []SignIn {
	// Keep every sign-in out while the proxy lacks grants, sign-ins or a CA
	if p.grants == nil || p.signIns == nil || p.certs == nil {
		return nil
	}
	return p.signIns()
}

// signInHost reports whether a host on the port serves an endpoint of one of the home's sign-ins, whose traffic the
// proxy opens to answer it.
func (p *Proxy) signInHost(host string, port int) bool {
	return slices.ContainsFunc(p.signInsOf(), func(s SignIn) bool {
		return at(s.Token, host, port) || at(s.Revoke, host, port)
	})
}

// at reports whether an endpoint lies at the host and port.
func at(endpoint, host string, port int) bool {
	u, err := url.Parse(endpoint)
	// Match no endpoint that fails to read or is left out
	if endpoint == "" || err != nil {
		return false
	}
	want := signInPort
	// Take the port the endpoint names
	if p := u.Port(); p != "" {
		want, _ = strconv.Atoi(p)
	}
	return strings.EqualFold(u.Hostname(), host) && want == port
}

// endpointOf hands back the sign-in whose endpoint a request inside a tunnel reaches, and which of its endpoints.
func (p *Proxy) endpointOf(r *http.Request, t tunnelTo) (SignIn, endpoint) {
	// Answer a POST alone, as both endpoints take nothing else
	if !strings.EqualFold(r.Method, http.MethodPost) {
		return SignIn{}, noEndpoint
	}
	// Look at every sign-in of the home
	for _, s := range p.signInsOf() {
		// Name the endpoint the request reaches
		switch {
		case reaches(s.Token, r, t):
			return s, tokenEndpoint
		case reaches(s.Revoke, r, t):
			return s, revokeEndpoint
		}
	}
	return SignIn{}, noEndpoint
}

// reaches reports whether a request inside the tunnel goes to the endpoint. Paths match in any case once each is
// cleaned and its trailing slash trimmed, as a host may serve every spelling of the endpoint.
func reaches(endpoint string, r *http.Request, t tunnelTo) bool {
	u, err := url.Parse(endpoint)
	return endpoint != "" && err == nil && at(endpoint, t.host, t.port) && config.MatchEndpoint(u.Path, r.URL.Path)
}

// servesTokens reports whether a host on the port serves the token endpoint of a sign-in whose tokens stay on the host.
func (p *Proxy) servesTokens(host string, port int) bool {
	return slices.ContainsFunc(p.signInsOf(), func(s SignIn) bool { return !s.Passthrough && at(s.Token, host, port) })
}

// atEndpoint serves a request to a sign-in's endpoint and reports whether it answered it. The host answers a refresh
// and a revoke itself, and lets the token endpoint's answer to every other grant become a grant the cage holds
// stand-ins of.
func (p *Proxy) atEndpoint(w http.ResponseWriter, r *http.Request, t tunnelTo, forward func(*http.Request)) bool {
	s, kind := p.endpointOf(r, t)
	// Leave a request to no sign-in endpoint to the host's bindings
	if kind == noEndpoint {
		return false
	}
	body, err := readAll(r)
	// Turn away a request too large to read
	if err != nil {
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return true
	}
	u := urlOf(r, t.host, t.port)
	in := &audit.Injection{Secret: s.Name}
	// Let the tokens of a sign-in under passthrough reach the cage, keeping their hashes on the host
	if s.Passthrough {
		in.Mode = audit.Passthrough
		p.audit.Request(t.source, r.Method, u, audit.Listed(t.rule, true), in)
		// Leave a revoke to the endpoint, as the cage holds the real tokens
		if kind == tokenEndpoint {
			r = r.WithContext(context.WithValue(r.Context(), signInKey{}, signInMark{name: s.Name, passthrough: true}))
		}
		forward(r)
		return true
	}
	// Answer a revoke on the host, ending the grant without a word to the endpoint
	if kind == revokeEndpoint {
		// Report a grant that fails to drop
		if _, err := p.grants.Revoke(s.Name, string(body)); err != nil {
			p.log.Warn("revoke", "secret", s.Name, "err", err)
			http.Error(w, "o3s failed to end sign-in "+s.Name, http.StatusInternalServerError)
			return true
		}
		p.audit.Request(t.source, r.Method, u, audit.Listed(t.rule, true), in)
		w.WriteHeader(http.StatusOK)
		return true
	}
	params, media := paramsOf(r.Header.Get("Content-Type"), body)
	refresh := params["refresh_token"]
	// Answer the cage's refresh with the stand-ins it holds, as the host refreshes the real tokens itself
	if params["grant_type"] == "refresh_token" && len(standin.Find(refresh)) > 0 {
		p.replay(w, r, t, s.Name, refresh)
		return true
	}
	// Turn away a stand-in in the body that the sign-in's grants cannot vouch for
	if refused := p.vouch(string(body), s.Name, t.host); refused != nil {
		v := audit.Denied(refused.rule)
		p.audit.Request(t.source, r.Method, u, v, nil)
		deny(w, v, refused.status, refused.text)
		return true
	}
	body, refused := p.resolveBody(r, t, body, media, params, s.Name)
	// Turn away a stand-in in the body outside the fields that trade a token, or whose token fails to come
	if refused != nil {
		p.refuseSignIn(w, r, t, refused)
		return true
	}
	r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	r.Header.Set("Content-Length", strconv.Itoa(len(body)))
	mark := signInMark{name: s.Name, exchange: grants.Exchange{ClientID: params["client_id"], ClientSecret: params["client_secret"], JSON: media == "application/json"}}
	p.audit.Request(t.source, r.Method, u, audit.Listed(t.rule, true), in)
	forward(r.WithContext(context.WithValue(r.Context(), signInKey{}, mark)))
	return true
}

// resolveBody hands back a token endpoint's request body with the real token in place of each stand-in of the
// sign-in, written for the body's media type, as a grant that trades a token for another takes it. It swaps a
// stand-in that fills a top-level field that trades a token alone, and hands back the refusal of a stand-in found
// anywhere else, which would carry the real token where the cage reads it back, or of a stand-in whose token fails to
// come.
func (p *Proxy) resolveBody(r *http.Request, t tunnelTo, body []byte, media string, params map[string]string, name string) ([]byte, *signInRefusal) {
	text := string(body)
	swapped := map[string]bool{}
	// Swap each stand-in of the sign-in the body holds
	for _, s := range p.grants.Find(text) {
		// Pass over a stand-in already swapped
		if swapped[s.Text] {
			continue
		}
		fields := slices.DeleteFunc(slices.Clone(exchangeFields), func(f string) bool { return params[f] != s.Text })
		// Turn away a stand-in anywhere but whole in a field that trades a token
		if len(fields) == 0 || strings.Count(text, standin.Core(s.Text)) != len(fields) {
			return nil, &signInRefusal{status: http.StatusForbidden, rule: audit.UnboundStandIn, secret: name,
				text: "o3s keeps a stand-in of sign-in " + name + " from " + t.host + " outside " + strings.Join(exchangeFields, " and ")}
		}
		token, refused := p.resolve(r, t, name, s.Text)
		// Hand back the refusal of a stand-in whose token fails to come
		if refused != nil {
			return nil, refused
		}
		text = strings.ReplaceAll(text, s.Text, escapeFor(media, token))
		swapped[s.Text] = true
	}
	return []byte(text), nil
}

// escapeFor writes a token as a body of the media type holds it.
func escapeFor(media, token string) string {
	// Escape a token for JSON text, and for a form otherwise
	if media == "application/json" {
		b, _ := json.Marshal(token)
		return string(b[1 : len(b)-1])
	}
	return url.QueryEscape(token)
}

// replay answers the cage's refresh with the latest answer of the grant the refresh stand-in belongs to, carrying the
// stand-ins the grant issued last.
func (p *Proxy) replay(w http.ResponseWriter, r *http.Request, t tunnelTo, name, refresh string) {
	u := urlOf(r, t.host, t.port)
	a, ok, err := p.grants.Replay(name, refresh)
	// Turn away a refresh stand-in the sign-in never issued
	if !ok {
		v := audit.Denied(audit.UnknownStandIn)
		p.audit.Request(t.source, r.Method, u, v, nil)
		deny(w, v, http.StatusForbidden, "o3s keeps a stand-in this home never issued from "+t.host)
		return
	}
	// Tell the cage's tool to sign in again where the grant ended, as OAuth names it
	if errors.Is(err, grants.ErrEnded) {
		v := audit.Denied(audit.EndedStandIn)
		p.audit.Request(t.source, r.Method, u, v, &audit.Injection{Secret: name})
		nameVerdict(w, v)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant", "error_description": "o3s ended sign-in " + name + ", sign in again"})
		return
	}
	// Report an answer that fails to render
	if err != nil {
		p.log.Warn("replay", "secret", name, "err", err)
		http.Error(w, "o3s failed to answer the refresh of sign-in "+name, http.StatusInternalServerError)
		return
	}
	p.audit.Request(t.source, r.Method, u, audit.Listed(t.rule, true), &audit.Injection{Secret: name})
	w.Header().Set("Content-Type", a.Media)
	w.Header().Set("Content-Length", strconv.Itoa(len(a.Body)))
	_, _ = w.Write(a.Body)
}

// vouch hands back the refusal of a text that holds a stand-in no grant of the sign-in vouches for, or nil.
func (p *Proxy) vouch(text, name, host string) *signInRefusal {
	// Look at every stand-in the text holds, a secret's marker among them
	for _, s := range p.grants.Find(text) {
		// Turn away a stand-in of another sign-in or none
		if s.Name != name {
			return unvouched(s, host)
		}
		// Turn away a stand-in of a grant that ended
		if s.Ended {
			return unvouched(s, host)
		}
	}
	return nil
}

// unvouched is the refusal of a stand-in the home cannot vouch for here. One the home issued names its sign-in, and
// any other names the host alone, so the cage never reads which sign-ins another home holds.
func unvouched(s grants.StandIn, host string) *signInRefusal {
	// Name what keeps the stand-in from the host
	switch {
	case s.Name == "":
		return &signInRefusal{status: http.StatusForbidden, rule: audit.UnknownStandIn, text: "o3s keeps a stand-in this home never issued from " + host}
	case s.Ended:
		return &signInRefusal{status: http.StatusForbidden, rule: audit.EndedStandIn, secret: s.Name, text: "o3s keeps a stand-in of sign-in " + s.Name + " from " + host + ", as the sign-in ended: sign in again"}
	}
	return &signInRefusal{status: http.StatusForbidden, rule: audit.UnboundStandIn, secret: s.Name, text: "o3s keeps a stand-in of sign-in " + s.Name + " from " + host + ", which binds no " + s.Name}
}

// signIn swaps the real token of each stand-in of a bound sign-in in the sign-in's headers, refreshing a due token
// first, and checks a token that passes through against its binding's rules. It changes header values alone, so the
// request keeps its framing.
func (p *Proxy) signIn(r *http.Request, t tunnelTo, secs []Secret) signInCarriage {
	var c signInCarriage
	// Leave every request alone while the proxy keeps no grants
	if p.grants == nil {
		return c
	}
	now := time.Now()
	// Take each sign-in the host binds
	for _, sec := range secs {
		// Pass over every binding of a secret
		if !sec.SignIn {
			continue
		}
		headers := signInHeaders(sec.Sites)
		// Hold a token that passes through to its binding's rules
		if sec.Passthrough {
			// Pass over a request that carries none of the sign-in's tokens
			if !carriesToken(r.Header, headers, func(token string) bool { return p.grants.Holds(sec.Name, token) }) {
				continue
			}
			// Turn away a request the binding forbids
			if rule := sec.refusal(r, t.port, now); rule != "" {
				c.refusal = &signInRefusal{status: http.StatusForbidden, rule: ruleName(sec.Name, rule), secret: sec.Name, text: fmt.Sprintf("o3s keeps %s from this request to %s, as %s forbids it", sec.Name, t.host, ruleName(sec.Name, rule))}
				return c
			}
			c.names, c.passthrough = append(c.names, sec.Name), true
			continue
		}
		sites, standIn, refusal := p.swapSignIn(r, t, sec, headers, now)
		// Turn away a request the sign-in cannot go with
		if refusal != nil {
			c.refusal = refusal
			return c
		}
		// Note a sign-in the request carries
		if len(sites) > 0 {
			c.names, c.sites = append(c.names, sec.Name), append(c.sites, sites...)
			// Note the first stand-in the request carried with its sign-in
			if c.standIn == "" {
				c.standIn, c.signIn = standIn, sec.Name
			}
		}
	}
	return c
}

// swapSignIn puts the real token in place of each stand-in of the sign-in in its headers, and hands back the headers
// it went to and the first stand-in it swapped, or the refusal of a request the binding forbids or whose grant ended.
func (p *Proxy) swapSignIn(r *http.Request, t tunnelTo, sec Secret, headers []string, now time.Time) ([]string, string, *signInRefusal) {
	var sites []string
	var first string
	// Look at each header the sign-in goes in
	for _, h := range headers {
		vs := r.Header.Values(h)
		// Swap each value on its own
		for i, v := range vs {
			out, swapped, refusal := p.swapCredential(v, func(text string) (string, string, *signInRefusal) {
				return p.resolveIn(text, t, sec, now, r)
			})
			// Turn away the request on the first refusal
			if refusal != nil {
				return nil, "", refusal
			}
			// Note the header and the stand-in where the value changed
			if swapped != "" {
				vs[i] = out
				first = cmp.Or(first, swapped)
				site := Header + ":" + strings.ToLower(h)
				// Name each header once
				if !slices.Contains(sites, site) {
					sites = append(sites, site)
				}
			}
		}
	}
	return sites, first, nil
}

// resolveIn hands back a text with the real token in place of each stand-in of the sign-in, and the first stand-in it
// swapped.
func (p *Proxy) resolveIn(text string, t tunnelTo, sec Secret, now time.Time, r *http.Request) (string, string, *signInRefusal) {
	var first string
	// Swap each stand-in of the sign-in the text holds
	for _, s := range p.grants.Find(text) {
		// Leave every stand-in of another sign-in to the check after the swaps
		if s.Name != sec.Name {
			continue
		}
		// Turn away a request the binding forbids
		if rule := sec.refusal(r, t.port, now); rule != "" {
			return "", "", &signInRefusal{status: http.StatusForbidden, rule: ruleName(sec.Name, rule), secret: sec.Name, text: fmt.Sprintf("o3s keeps %s from this request to %s, as %s forbids it", sec.Name, t.host, ruleName(sec.Name, rule))}
		}
		token, refused := p.resolve(r, t, sec.Name, s.Text)
		// Hand back the refusal of a stand-in whose token fails to come
		if refused != nil {
			return "", "", refused
		}
		text = strings.ReplaceAll(text, s.Text, token)
		first = cmp.Or(first, s.Text)
	}
	return text, first, nil
}

// resolve hands back the real token of a sign-in's stand-in, refreshed where it is due, or the refusal of a stand-in
// whose grant ended or whose refresh failed for now.
func (p *Proxy) resolve(r *http.Request, t tunnelTo, name, standIn string) (string, *signInRefusal) {
	ctx, cancel := context.WithTimeout(r.Context(), refreshTimeout)
	defer cancel()
	token, err := p.grants.Resolve(ctx, name, standIn, p.refresher(name))
	// Turn away the stand-in of a grant that ended
	if errors.Is(err, grants.ErrEnded) {
		return "", unvouched(grants.StandIn{Name: name, Ended: true}, t.host)
	}
	// Report a refresh that failed for now
	if err != nil {
		p.log.Warn("refresh", "secret", name, "err", err)
		return "", &signInRefusal{status: http.StatusBadGateway, rule: t.rule, unreached: true, secret: name, text: "o3s failed to refresh sign-in " + name + " for " + t.host}
	}
	return token, nil
}

// swapCredential applies a swap to a header value in the clear, or to the credential inside a Basic value, and hands
// back the value with the swap made, and the first stand-in it swapped.
func (p *Proxy) swapCredential(v string, swap func(string) (string, string, *signInRefusal)) (string, string, *signInRefusal) {
	scheme, raw, basic := basicCredential(v)
	// Swap inside a Basic credential that holds a stand-in
	if basic && len(standin.Find(raw)) > 0 {
		out, first, refusal := swap(raw)
		return scheme + " " + base64.StdEncoding.EncodeToString([]byte(out)), first, refusal
	}
	return swap(v)
}

// signInHeaders are the headers a sign-in's binding names, and the auth headers for a binding that names every header.
func signInHeaders(sites []string) []string {
	var out []string
	// Take the header each site names
	for _, site := range sites {
		// Read the header the site names, or the auth headers for every header
		switch named, one := strings.CutPrefix(site, Header+":"); {
		case one:
			out = append(out, named)
		case site == Header:
			out = append(out, authHeaders...)
		}
	}
	return out
}

// carriesToken reports whether a value of the headers holds a token the check knows, in the clear or inside a Basic
// credential.
func carriesToken(h http.Header, headers []string, known func(string) bool) bool {
	// Look at every value of every header
	for _, name := range headers {
		// Look at each value on its own
		for _, v := range h.Values(name) {
			parts := strings.Fields(v)
			// Take the parts of a Basic credential too
			if _, raw, basic := basicCredential(v); basic {
				parts = append(parts, raw)
				parts = append(parts, strings.Split(raw, ":")...)
			}
			// Report the first part the check knows
			if slices.ContainsFunc(parts, func(s string) bool { return len(s) >= minCore && known(s) }) {
				return true
			}
		}
	}
	return false
}

// unvouchedIn hands back the refusal of a request whose auth headers, or the headers its bindings name, still hold a
// stand-in after every swap, which the home cannot vouch for here, or nil.
func (p *Proxy) unvouchedIn(r *http.Request, host string, secs []Secret) *signInRefusal {
	headers := slices.Clone(authHeaders)
	// Take the headers every binding names
	for _, sec := range secs {
		headers = append(headers, signInHeaders(sec.Sites)...)
	}
	// Look at every value of every header
	for _, name := range headers {
		// Look at each value on its own, in the clear and inside a Basic credential
		for _, v := range r.Header.Values(name) {
			_, raw, _ := basicCredential(v)
			// Turn away the first stand-in the value still holds, a marker of a secret the host leaves unbound among them
			if found := standin.Find(v + " " + raw); len(found) > 0 {
				return unvouched(p.standInOf(found[0]), host)
			}
		}
	}
	return nil
}

// standInOf hands back the stand-in a core names as the home's grants know it, by its core alone where they know
// none.
func (p *Proxy) standInOf(c string) grants.StandIn {
	// Know no stand-in while the proxy keeps no grants
	if p.grants == nil {
		return grants.StandIn{Text: c}
	}
	found := p.grants.Find(c)
	// Name the stand-in by its core where no grant issued it
	if len(found) == 0 {
		return grants.StandIn{Text: c}
	}
	return found[0]
}

// refresher refreshes a grant of the sign-in at its token endpoint within the request's context, with the client and
// the encoding of the request that bought the grant.
func (p *Proxy) refresher(name string) grants.Upstream {
	return func(ctx context.Context, ex grants.Exchange, refresh string) (grants.Answer, error) {
		i := slices.IndexFunc(p.signInsOf(), func(s SignIn) bool { return s.Name == name })
		// Refresh a sign-in the home still holds alone
		if i < 0 {
			return grants.Answer{}, grants.ErrRejected
		}
		body, media := refreshBody(ex, refresh)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.signInsOf()[i].Token, bytes.NewReader(body))
		// Hand back a token endpoint that fails to read
		if err != nil {
			return grants.Answer{}, err
		}
		host, port, err := target(req.URL.Host, signInPort)
		// Hand back a token endpoint that names no host
		if err != nil {
			return grants.Answer{}, err
		}
		rule, ok := p.rule("tcp", host, port)
		// Refresh at a token endpoint the allowlist lets through alone
		if !ok {
			return grants.Answer{}, errUndecided
		}
		req.Header.Set("Content-Type", media)
		req.Header.Set("Accept", "application/json")
		resp, err := p.pools.of(rule).secure.RoundTrip(decided(req, rule))
		// Hand back a token endpoint out of reach
		if err != nil {
			return grants.Answer{}, err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxSwapBody+1))
		// Hand back an answer that fails or outgrows the limit
		if err != nil || len(b) > maxSwapBody {
			return grants.Answer{}, fmt.Errorf("%w: %w", errUnreadableExchange, cmp.Or(err, errBodyTooLarge))
		}
		// End the grant where the endpoint turns the refresh token away for good
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
			params, _ := paramsOf(resp.Header.Get("Content-Type"), b)
			// Name the turn-away OAuth marks as final
			if params["error"] == "invalid_grant" {
				return grants.Answer{}, grants.ErrRejected
			}
		}
		// Hand back an answer other than a success
		if resp.StatusCode/100 != 2 {
			return grants.Answer{}, fmt.Errorf("token endpoint answered %d", resp.StatusCode)
		}
		return grants.Answer{Media: resp.Header.Get("Content-Type"), Body: b}, nil
	}
}

// refreshBody is the body of a refresh, in the encoding of the request that bought the grant, and its media type.
func refreshBody(ex grants.Exchange, refresh string) ([]byte, string) {
	params := map[string]string{"grant_type": "refresh_token", "refresh_token": refresh}
	// Name the client where the request that bought the grant named it
	if ex.ClientID != "" {
		params["client_id"] = ex.ClientID
	}
	// Name the client's secret where the request that bought the grant sent one
	if ex.ClientSecret != "" {
		params["client_secret"] = ex.ClientSecret
	}
	// Write JSON where the endpoint reads it
	if ex.JSON {
		b, _ := json.Marshal(params)
		return b, "application/json"
	}
	form := url.Values{}
	// Write each parameter into the form
	for k, v := range params {
		form.Set(k, v)
	}
	return []byte(form.Encode()), "application/x-www-form-urlencoded"
}

// paramsOf reads the top-level text fields of a JSON or form-encoded body, and hands back its media type.
func paramsOf(contentType string, body []byte) (map[string]string, string) {
	media, _, _ := mime.ParseMediaType(contentType)
	out := map[string]string{}
	// Read JSON by its fields and every other body as a form
	if media == "application/json" || strings.HasSuffix(media, "+json") {
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		// Keep each field that holds text
		for k, v := range m {
			// Take a field of text alone
			if s, ok := v.(string); ok {
				out[k] = s
			}
		}
		return out, "application/json"
	}
	form, _ := url.ParseQuery(string(body))
	// Keep the first value of each pair
	for k := range form {
		out[k] = form.Get(k)
	}
	return out, media
}

// readAll reads a request's body whole and puts it back, so it still goes on as sent.
func readAll(r *http.Request) ([]byte, error) {
	// Read nothing from a request without a body
	if r.Body == nil || r.Body == http.NoBody {
		return nil, nil
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxSwapBody+1))
	_ = r.Body.Close()
	// Turn away a body that fails or outgrows the limit
	if err != nil || len(b) > maxSwapBody {
		return nil, fmt.Errorf("%w: over %d bytes", errBodyTooLarge, maxSwapBody)
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	return b, nil
}

// markKeys notes on a request to an endpoint the sign-in declares for minting a key the stand-in it carried and the
// field the key comes back in, so the grant takes the key. Every other request goes on unmarked, and its answer
// reaches the cage as the host sent it.
func (p *Proxy) markKeys(r *http.Request, t tunnelTo, c signInCarriage) *http.Request {
	// Mark a request that carried a sign-in's stand-in alone
	if c.standIn == "" {
		return r
	}
	// Look at the sign-in whose stand-in the request carried
	for _, s := range p.signInsOf() {
		// Pass over every other sign-in
		if s.Name != c.signIn {
			continue
		}
		// Mark the request where it reaches an endpoint the sign-in declares
		for _, k := range s.Keys {
			// Take the declared endpoint the request reaches
			if reaches(k.URL, r, t) {
				return r.WithContext(context.WithValue(r.Context(), signInKey{}, signInMark{name: s.Name, standIn: c.standIn, field: k.Field}))
			}
		}
	}
	return r
}

// grant turns the answer to a sign-in's request into what the cage holds: a new grant's stand-ins for the token
// endpoint's answer, the same answer with its tokens' hashes kept under passthrough, or a stand-in for the key a
// declared endpoint mints. A success the grants fail to take reaches the cage as an error, and so does any other
// success to a request beyond a read of a host that serves a token endpoint that carries a grant's tokens at its top.
// Every failed answer goes back as it came.
func (p *Proxy) grant(resp *http.Response, t tunnelTo) error {
	mark, marked := signInMarkOf(resp.Request)
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	// Leave a failed answer as sent
	if resp.StatusCode/100 != 2 {
		return nil
	}
	// Take the answer the way the request asks
	switch {
	case marked && mark.passthrough:
		// Leave an answer as sent where it carries neither JSON nor a form
		if !grantMedia(media) || resp.Body == nil || resp.Body == http.NoBody {
			return nil
		}
		b, err := readAnswer(resp)
		// Turn away an answer that fails to read
		if err != nil {
			return err
		}
		// Keep an answer whose hashes fail to keep from the cage
		if err := p.grants.Note(mark.name, grants.Answer{Media: resp.Header.Get("Content-Type"), Body: b}); err != nil {
			return fmt.Errorf("%w: %w", errUnreadableExchange, err)
		}
		setBody(resp, b)
	case marked:
		// Fail an answer in a media type the grants read none of
		if !grantMedia(media) {
			return fmt.Errorf("%w: sign-in %s answered as %q", errUnreadableExchange, mark.name, media)
		}
		b, err := readAnswer(resp)
		// Turn away an answer that fails to read
		if err != nil {
			return err
		}
		a := grants.Answer{Media: resp.Header.Get("Content-Type"), Body: b}
		var out []byte
		// Take a new grant, or a key a declared endpoint minted for a stand-in
		switch mark.standIn {
		case "":
			out, err = p.grants.Grant(mark.name, mark.exchange, a)
		default:
			out, err = p.grants.Keys(mark.standIn, mark.field, a)
		}
		// Keep an answer the grants fail to take from the cage
		if err != nil {
			return fmt.Errorf("%w: %w", errUnreadableExchange, err)
		}
		setBody(resp, out)
	case !reads(resp.Request) && p.servesTokens(t.host, t.port) && tokenMedia(media):
		b, err := readAnswer(resp)
		// Turn away an answer that fails to read
		if err != nil {
			return err
		}
		// Keep a grant's tokens the host handed back off the token endpoint from the cage
		if (grants.Answer{Media: resp.Header.Get("Content-Type"), Body: b}).Carries(grants.GrantFields) {
			return fmt.Errorf("%w: a grant's tokens off the token endpoint of %s", errUnreadableExchange, t.host)
		}
		setBody(resp, b)
	}
	return nil
}

// reads reports whether a request only reads, as an exact GET or HEAD, which no token endpoint answers (RFC 6749
// section 3.2). A request in any other method, or one the proxy never saw, may reach one.
func reads(r *http.Request) bool {
	return r != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

// grantMedia reports whether a media type is one a token endpoint answers in: JSON or a form.
func grantMedia(media string) bool {
	return media == "application/json" || strings.HasSuffix(media, "+json") || media == "application/x-www-form-urlencoded"
}

// tokenMedia reports whether a media type is one a tool reads a grant's tokens from: JSON, a form, plain text, or
// none named.
func tokenMedia(media string) bool {
	return grantMedia(media) || media == "" || media == "text/plain" || media == "text/json"
}

// readAnswer reads an answer's body whole, empty for an answer without one. It turns away a body in an encoding
// beyond the one the transport unpacks itself, and one that fails or outgrows the limit.
func readAnswer(resp *http.Response) ([]byte, error) {
	// Read nothing from an answer without a body
	if resp.Body == nil || resp.Body == http.NoBody {
		return nil, nil
	}
	// Turn away a body in an encoding beyond the one the transport unpacks itself
	if enc := strings.ToLower(resp.Header.Get("Content-Encoding")); enc != "" && enc != "identity" {
		return nil, fmt.Errorf("%w: encoded as %s", errUnreadableExchange, enc)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxSwapBody+1))
	_ = resp.Body.Close()
	// Turn away an answer that fails or outgrows the limit
	if err != nil || len(b) > maxSwapBody {
		return nil, fmt.Errorf("%w: %w", errUnreadableExchange, cmp.Or(err, errBodyTooLarge))
	}
	return b, nil
}

// setBody hands the cage an answer's body in place of the one it came with.
func setBody(resp *http.Response, b []byte) {
	resp.Body = io.NopCloser(bytes.NewReader(b))
	resp.ContentLength = int64(len(b))
	resp.Header.Set("Content-Length", strconv.Itoa(len(b)))
}

// signInMarkOf hands back what the answer to a sign-in's request turns into, and reports whether the request is one.
func signInMarkOf(r *http.Request) (signInMark, bool) {
	// Report a request the proxy never saw
	if r == nil {
		return signInMark{}, false
	}
	m, ok := r.Context().Value(signInKey{}).(signInMark)
	return m, ok
}

// signInForms lists the forms of every real token the grants hold of the sign-ins the bindings name and of those whose
// token or revocation endpoint the host serves, which the cage never reads.
func (p *Proxy) signInForms(t tunnelTo, secs []Secret) [][]byte {
	// Mask nothing while the proxy keeps no grants
	if p.grants == nil {
		return nil
	}
	var names []string
	// Take every bound sign-in whose tokens stay on the host
	for _, sec := range secs {
		// Take a sign-in with stand-ins alone
		if sec.SignIn && !sec.Passthrough {
			names = append(names, sec.Name)
		}
	}
	// Take every sign-in whose endpoints the host serves and whose tokens stay on the host
	for _, s := range p.signInsOf() {
		// Take a sign-in with stand-ins at its own endpoints alone
		if !s.Passthrough && (at(s.Token, t.host, t.port) || at(s.Revoke, t.host, t.port)) {
			names = append(names, s.Name)
		}
	}
	slices.Sort(names)
	var all [][]byte
	// Add the forms of each token of each sign-in once
	for _, name := range slices.Compact(names) {
		// Add the forms of each token
		for _, token := range p.grants.Tokens(name) {
			all = append(all, secretForms(token)...)
		}
	}
	return all
}

// refuseSignIn turns a request away with the refusal, naming the sign-in it is about where it names one.
func (p *Proxy) refuseSignIn(w http.ResponseWriter, r *http.Request, t tunnelTo, refused *signInRefusal) {
	var in *audit.Injection
	// Name the sign-in the refusal is about
	if refused.secret != "" {
		in = &audit.Injection{Secret: refused.secret}
	}
	verdict := audit.Denied(refused.rule)
	// Name a refresh that failed for now as a host out of reach
	if refused.unreached {
		verdict = audit.Unreached(refused.rule)
	}
	p.audit.Request(t.source, r.Method, urlOf(r, t.host, t.port), verdict, in)
	deny(w, verdict, refused.status, refused.text)
}
