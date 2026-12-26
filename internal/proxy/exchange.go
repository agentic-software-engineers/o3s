package proxy

import (
	"bytes"
	"cmp"
	"context"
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
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// The names of the fields that hold a token, in lower case without underscores, as the registry token spec, OAuth 2.0
// (RFC 6749, section 5.1) and OpenID Connect name them. A binding without a token endpoint takes a stand-in for each
// at any depth of every answer its secret buys.
var tokenNames = []string{"token", "accesstoken", "refreshtoken", "idtoken"}

// refreshName is the name of the field that holds a refresh token, which has no end of its own.
const refreshName = "refreshtoken"

// tokenSpec is what a token endpoint's spec defines of its answer: the top-level fields that hold a token, and the
// ones of them the answer holds at least one of.
type tokenSpec struct {
	fields   []string
	required []string
}

// tokenSpecs holds what each spec a binding's token endpoint follows defines of its answer: the registry token spec,
// whose answer holds token and access_token as one token under two names, beside the refresh_token an offline token
// asks for.
var tokenSpecs = map[string]tokenSpec{
	config.RegistrySpec: {fields: []string{"token", "access_token", "refresh_token"}, required: []string{"token", "access_token"}},
}

// defaultTokenLife is how long a registry's token lasts where its answer names no lifetime, as the registry token spec
// sets it.
const defaultTokenLife = 60 * time.Second

// maxStandIns is how many stand-ins one entry keeps, the newest first.
const maxStandIns = 64

// primeSize is how much of a token answer the proxy rewrites before it hands the answer on, so a short answer that
// breaks fails whole.
const primeSize = 32 << 10

var (
	// errUnreadableExchange reports a token answer the proxy fails to read, which it keeps from the cage.
	errUnreadableExchange = errors.New("token answer the proxy cannot read")
	// errTokenOffEndpoint reports an answer that hands back a token off its binding's token endpoint, which the proxy
	// keeps from the cage.
	errTokenOffEndpoint = errors.New("token answer off the token endpoint")
)

// carriedKey marks a request that carried a secret or a stand-in to the host, holding a purchase.
type carriedKey struct{}

// reach is where a request that carried a secret stands to the token endpoint its binding declares.
type reach int

// The places a request that carried a secret reaches.
const (
	// anywhere is a request whose binding declares no token endpoint, so every answer may hand back tokens.
	anywhere reach = iota
	// atEndpoint is a request to the binding's token endpoint.
	atEndpoint
	// offEndpoint is a request elsewhere on the host that may still reach a token endpoint, as it does more than read.
	offEndpoint
)

// purchase is what a request carried: the secret that buys the tokens its answer hands back, the secret's name, the
// spec its token endpoint's answer follows, and where the request stands to that endpoint.
type purchase struct {
	secret string
	name   string
	spec   string
	reach  reach
}

// purchaseOf is what a request that carried the secret buys, and reports whether its answer may hand back tokens: every
// answer where the binding declares no token endpoint, the endpoint's answer, and the answer to a request elsewhere
// that does more than read.
func purchaseOf(sec Secret, r *http.Request) (purchase, bool) {
	bought := purchase{secret: sec.Value, name: sec.Name, spec: sec.Exchange.Spec}
	// Place the request by the endpoint the binding declares
	switch {
	case sec.Exchange.Path == "":
		bought.reach = anywhere
	case config.MatchEndpoint(sec.Exchange.Path, r.URL.Path):
		bought.reach = atEndpoint
	case !reads(r):
		bought.reach = offEndpoint
	default:
		return purchase{}, false
	}
	return bought, true
}

// reads reports whether a request only reads, as an exact GET or HEAD, which no token endpoint answers. A request in
// any other method may reach one.
func reads(r *http.Request) bool {
	return r.Method == http.MethodGet || r.Method == http.MethodHead
}

// standIn is what the cage holds in place of a token a host handed back for the secret.
type standIn struct {
	marker string
	token  string
	secret string
	until  time.Time
}

// exchanges keeps the tokens hosts hand back for their secrets, each entry's under it, and the stand-ins the cage holds
// in their place.
type exchanges struct {
	now func() time.Time

	mu      sync.Mutex
	byEntry map[string][]standIn
}

// newExchanges starts an empty keep that reads the time from the clock.
func newExchanges(now func() time.Time) *exchanges {
	return &exchanges{now: now, byEntry: map[string][]standIn{}}
}

// add keeps a token under the entry with the secret it was bought with and the moment it ends, zero for none, and hands
// back its stand-in.
func (e *exchanges) add(entry, secret, token string, until time.Time) (string, error) {
	marker, err := standin.New()
	// Hand back a stand-in that fails to draw
	if err != nil {
		return "", err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	kept := append([]standIn{{marker: marker, token: token, secret: secret, until: until}}, e.byEntry[entry]...)
	e.byEntry[entry] = kept[:min(len(kept), maxStandIns)]
	return marker, nil
}

// live hands back the stand-ins the entry holds for a secret as pairs of stand-in and token, dropping every one that
// ended.
func (e *exchanges) live(entry, secret string) []string {
	now := e.now()
	e.mu.Lock()
	defer e.mu.Unlock()
	kept := slices.DeleteFunc(e.byEntry[entry], func(s standIn) bool {
		return !s.until.IsZero() && !now.Before(s.until)
	})
	e.byEntry[entry] = kept
	pairs := make([]string, 0, 2*len(kept))
	// Pair each stand-in of the secret with its token
	for _, s := range kept {
		// Take a stand-in the secret bought
		if s.secret == secret {
			pairs = append(pairs, s.marker, s.token)
		}
	}
	return pairs
}

// keep drops every stand-in under the entry that a secret outside the ones given bought, and the entry whole where it
// binds none.
func (e *exchanges) keep(entry string, secrets []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	kept := slices.DeleteFunc(e.byEntry[entry], func(s standIn) bool { return !slices.Contains(secrets, s.secret) })
	// Let go of an entry left without stand-ins
	if len(kept) == 0 {
		delete(e.byEntry, entry)
		return
	}
	e.byEntry[entry] = kept
}

// end sets the moment the entry's stand-ins end.
func (e *exchanges) end(entry string, markers []string, until time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	kept := e.byEntry[entry]
	// Set the moment on each of the stand-ins named
	for i := range kept {
		// Set it on a stand-in named
		if slices.Contains(markers, kept[i].marker) {
			kept[i].until = until
		}
	}
}

// tokens hands back the entry's live tokens, dropping every one that ended or was bought with another secret.
func (e *exchanges) tokens(entry, secret string) []string {
	pairs := e.live(entry, secret)
	tokens := make([]string, 0, len(pairs)/2)
	// Take the token of each pair
	for i := 1; i < len(pairs); i += 2 {
		tokens = append(tokens, pairs[i])
	}
	return tokens
}

// standInSites are the sites of the secret a stand-in goes back into: every one but the query and the client
// certificate.
func standInSites(sites []string) []string {
	return slices.DeleteFunc(slices.Clone(sites), func(s string) bool { return s == Query || s == Cert })
}

// markCarried notes on the request what it carried, so its answer counts as an exchange bought with that secret.
func markCarried(r *http.Request, bought purchase) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), carriedKey{}, bought))
}

// carried hands back what a request carried, and reports whether it carried a secret whose answer may buy tokens.
func carried(r *http.Request) (purchase, bool) {
	// Report a request the proxy never saw
	if r == nil {
		return purchase{}, false
	}
	bought, ok := r.Context().Value(carriedKey{}).(purchase)
	return bought, ok
}

// tokenMedia reports whether a media type is one a tool reads a token from: JSON, a form, plain text, or none named.
func tokenMedia(media string) bool {
	return jsonMedia(media) || media == "application/x-www-form-urlencoded" || media == "" || media == "text/plain"
}

// jsonMedia reports whether a media type is JSON.
func jsonMedia(media string) bool {
	return media == "application/json" || strings.HasSuffix(media, "+json")
}

// exchange keeps every token a successful answer to a request that carried a secret hands back, under the secret, and
// rewrites the answer with a stand-in in place of each. Where the binding declares no token endpoint, it takes every
// token field at any depth of a JSON or form answer as it streams. The declared endpoint's answer it reads whole, takes
// the top-level fields its spec defines alone, and fails whole where it reads as neither JSON nor a form, lacks its
// token, or holds a token it cannot keep. An answer elsewhere on that host to a request that does more than read fails
// where it hands back a token. An answer that breaks before the proxy hands any of it on fails whole, and one that
// breaks later ends the connection.
func (p *Proxy) exchange(resp *http.Response, entry string) error {
	bought, ok := carried(resp.Request)
	// Leave an answer as sent where it answers a request without a secret, fails, or answers a HEAD
	if !ok || resp.StatusCode/100 != 2 || resp.Request.Method == http.MethodHead {
		return nil
	}
	// Check an answer off the token endpoint for a token it hands back
	if bought.reach == offEndpoint {
		return guardOffEndpoint(resp, bought)
	}
	declared := bought.reach == atEndpoint
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	form := media == "application/x-www-form-urlencoded"
	// Turn away a declared endpoint's answer that carries neither JSON nor a form
	if declared && !form && !jsonMedia(media) {
		_ = resp.Body.Close()
		return fmt.Errorf("%w: typed %q", errUnreadableExchange, media)
	}
	// Leave any other answer as sent where it carries no body, or neither JSON nor a form
	if !declared && (resp.Body == nil || resp.Body == http.NoBody || (!form && !jsonMedia(media))) {
		return nil
	}
	// Turn away a body in an encoding beyond the one the transport unpacks itself
	if enc := strings.ToLower(resp.Header.Get("Content-Encoding")); enc != "" && enc != "identity" {
		_ = resp.Body.Close()
		return fmt.Errorf("%w: encoded as %s", errUnreadableExchange, enc)
	}
	a := &answer{keep: p.exchanged, entry: entry, secret: bought.secret, issued: p.exchanged.now()}
	size := primeSize
	// Hold a declared endpoint's answer to its spec, read whole
	if declared {
		spec := tokenSpecs[bought.spec]
		a.spec, a.registry, size = &spec, true, maxSwapBody
	}
	var rw *rewriter
	// Read a form pair by pair and every other answer as JSON
	if form {
		rw = newFormRewriter(resp.Body, a)
	} else {
		rw = newJSONRewriter(resp.Body, a)
	}
	// Fail the whole answer where it breaks before the proxy hands any of it on
	if err := rw.prime(size); err != nil {
		_ = resp.Body.Close()
		return fmt.Errorf("%w: %w", errUnreadableExchange, err)
	}
	// Fail a declared endpoint's answer that outgrows the limit
	if declared && !rw.done {
		_ = resp.Body.Close()
		return fmt.Errorf("%w: %w", errUnreadableExchange, errBodyTooLarge)
	}
	// Fail a declared endpoint's answer that lacks its token
	if declared && !a.held {
		_ = resp.Body.Close()
		return fmt.Errorf("%w: no %s at its top", errUnreadableExchange, strings.Join(a.spec.required, " or "))
	}
	resp.Body = rw
	resp.Header.Del("Content-Length")
	resp.ContentLength = -1
	// Name the length where the whole answer is rewritten already
	if rw.done {
		resp.ContentLength = int64(rw.out.Len())
		resp.Header.Set("Content-Length", strconv.Itoa(rw.out.Len()))
	}
	return nil
}

// guardOffEndpoint fails an answer that hands back a token in a top-level field of the spec, read whole as JSON or a
// form, and hands every other answer on as sent.
func guardOffEndpoint(resp *http.Response, bought purchase) error {
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	// Leave an answer as sent where it carries no body, or a media type no tool reads a token from
	if resp.Body == nil || resp.Body == http.NoBody || !tokenMedia(media) {
		return nil
	}
	// Turn away a body in an encoding beyond the one the transport unpacks itself
	if enc := strings.ToLower(resp.Header.Get("Content-Encoding")); enc != "" && enc != "identity" {
		_ = resp.Body.Close()
		return fmt.Errorf("%w: encoded as %s", errUnreadableExchange, enc)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSwapBody+1))
	_ = resp.Body.Close()
	// Turn away an answer that breaks or outgrows the limit
	if err != nil || len(body) > maxSwapBody {
		return fmt.Errorf("%w: %w", errUnreadableExchange, cmp.Or(err, errBodyTooLarge))
	}
	// Turn away an answer that hands back a token
	if carriesToken(body, tokenSpecs[bought.spec].fields) {
		return errTokenOffEndpoint
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return nil
}

// carriesToken reports whether a body holds a value at its top under one of the fields, read as JSON and as a form
// whatever media type it names.
func carriesToken(body []byte, fields []string) bool {
	var m map[string]any
	// Report a JSON object that holds one of the fields
	if json.Unmarshal(body, &m) == nil && slices.ContainsFunc(fields, func(f string) bool { return m[f] != nil && m[f] != "" }) {
		return true
	}
	form, _ := url.ParseQuery(string(body))
	return slices.ContainsFunc(fields, func(f string) bool { return form.Get(f) != "" })
}

// answer keeps the tokens one answer hands back, one stand-in for each token, and sets when its access tokens end. A
// declared endpoint's answer follows its spec, and notes whether it held a token its spec requires.
type answer struct {
	keep   *exchanges
	entry  string
	secret string
	spec   *tokenSpec

	markers  map[string]string
	access   []string
	issued   time.Time
	life     time.Duration
	registry bool
	held     bool
}

// tokenName reports whether a field's name, in any case and with or without underscores, names a token.
func tokenName(name string) bool {
	return slices.Contains(tokenNames, normalName(name))
}

// normalName is a field's name in lower case without underscores.
func normalName(name string) string {
	return strings.ReplaceAll(strings.ToLower(name), "_", "")
}

// specField reports whether the spec of a declared endpoint's answer defines a top-level field by the exact name.
func (a *answer) specField(name string) bool {
	return a.spec != nil && slices.Contains(a.spec.fields, name)
}

// checkField holds a top-level member of a declared endpoint's answer to its spec: a field of the spec holds text, and
// no name spells one of them in another case.
func (a *answer) checkField(name string, text bool) error {
	// Take every member of an answer that follows no spec
	if a.spec == nil {
		return nil
	}
	// Turn away a field of the spec that holds other than text
	if a.specField(name) && !text {
		return fmt.Errorf("%s holds other than text", name)
	}
	// Turn away a name that spells a field of the spec in another case
	if !a.specField(name) && slices.ContainsFunc(a.spec.fields, func(f string) bool { return strings.EqualFold(f, name) }) {
		return fmt.Errorf("%s spells a token field in another case", name)
	}
	return nil
}

// standIn keeps the token the field names and hands back its stand-in. A value too short to tell apart from chance
// fails a declared endpoint's answer, as the proxy can keep it from the cage only whole, and stays as sent in any
// other answer, as it holds no token worth keeping and masking it would blot out its text everywhere.
func (a *answer) standIn(name, token string) (string, error) {
	// Turn away a declared endpoint's token too short to keep
	if a.spec != nil && len(token) < minCore {
		return "", fmt.Errorf("%s too short to keep", name)
	}
	// Note a token the spec requires
	if a.spec != nil && slices.Contains(a.spec.required, name) {
		a.held = true
	}
	// Leave a value too short to be a token as sent
	if len(token) < minCore {
		return token, nil
	}
	// Hand back the stand-in a token already holds
	if m, ok := a.markers[token]; ok {
		return m, nil
	}
	refresh := normalName(name) == refreshName
	var until time.Time
	// End an access token with its lifetime, and keep a refresh token while its secret holds
	if !refresh {
		until = a.until()
	}
	m, err := a.keep.add(a.entry, a.secret, token, until)
	// Hand back a stand-in that fails to draw
	if err != nil {
		return "", err
	}
	// Note an access token, whose end a later field may move
	if !refresh {
		a.access = append(a.access, m)
	}
	// Start the list of the answer's tokens with its first
	if a.markers == nil {
		a.markers = map[string]string{}
	}
	a.markers[token] = m
	return m, nil
}

// top reads a field at the top of the answer that bears on when its access tokens end: their lifetime, the moment
// they were issued, or the registry token that makes the registry token spec's default apply.
func (a *answer) top(name, value string) {
	// Read the field by its name
	switch name {
	case "expires_in":
		seconds, err := strconv.ParseFloat(value, 64)
		// Take a positive lifetime alone
		if err != nil || seconds <= 0 {
			return
		}
		a.life = time.Duration(seconds * float64(time.Second))
	case "issued_at":
		issued, err := time.Parse(time.RFC3339, value)
		// Take a moment that reads alone
		if err != nil {
			return
		}
		a.issued = issued
	case "token":
		a.registry = true
	default:
		return
	}
	a.keep.end(a.entry, a.access, a.until())
}

// until is when the answer's access tokens end: their lifetime after the moment they were issued, the registry token
// spec's default for a registry's answer that names none, and no end for every other answer that names none.
func (a *answer) until() time.Time {
	// Set no end where neither the answer nor the registry token spec names one
	if a.life == 0 && !a.registry {
		return time.Time{}
	}
	return a.issued.Add(cmp.Or(a.life, defaultTokenLife))
}

// refuseExchange records the refusal of an answer whose tokens the proxy keeps from the cage, naming the rule and the
// secret that bought it, beside the allow its request took.
func (p *Proxy) refuseExchange(r *http.Request, t tunnelTo, err error) {
	bought, _ := carried(r)
	rule := audit.UnreadableExchange
	// Name an answer that handed back a token off the token endpoint by its own rule
	if errors.Is(err, errTokenOffEndpoint) {
		rule = audit.TokenOffEndpoint
	}
	p.audit.Request(t.source, r.Method, urlOf(r, t.host, t.port), audit.Denied(rule), &audit.Injection{Secret: bought.name})
}
