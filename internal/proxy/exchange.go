package proxy

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// tokenSpec is what a token endpoint's spec defines of its answer: the top-level fields that hold a token, the ones
// of them the answer holds at least one of, the one that holds a refresh token, and whether an access token whose
// answer names no lifetime ends after the registry token spec's default.
type tokenSpec struct {
	fields      []string
	required    []string
	refresh     string
	defaultLife bool
}

// tokenSpecs holds what each spec a binding's token endpoint follows defines of its answer: the registry token spec,
// whose answer holds token and access_token as one token under two names beside the refresh_token an offline token
// asks for, and OAuth 2.0 (RFC 6749, section 5.1), whose
// answer requires access_token beside the optional refresh_token and OpenID Connect's id_token.
var tokenSpecs = map[string]tokenSpec{
	config.RegistrySpec: {fields: []string{"token", "access_token", "refresh_token"}, required: []string{"token", "access_token"}, refresh: "refresh_token", defaultLife: true},
	config.OAuthSpec:    {fields: []string{"access_token", "refresh_token", "id_token"}, required: []string{"access_token"}, refresh: "refresh_token"},
}

// defaultTokenLife is how long a registry's token lasts where its answer names no lifetime, as the registry token spec
// sets it.
const defaultTokenLife = 60 * time.Second

// maxStandIns is how many stand-ins one entry keeps, the newest first.
const maxStandIns = 64

// errUnreadableExchange reports a token answer the proxy fails to read, which it keeps from the cage.
var errUnreadableExchange = errors.New("token answer the proxy cannot read")

// errShortToken reports a required token too short to keep, which the proxy keeps from the cage.
var errShortToken = errors.New("required token too short to keep")

// carriedKey marks a request that carried a secret or a stand-in to its token endpoint, holding a purchase.
type carriedKey struct{}

// purchase is what a request to a token endpoint carried: the secret that buys the tokens its answer hands back, and
// the spec the endpoint's answer follows.
type purchase struct {
	secret string
	spec   string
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

// markCarried notes on a request to a token endpoint the secret it carries, itself or by a stand-in, and the spec the
// endpoint's answer follows, so its answer counts as an exchange bought with that secret.
func markCarried(r *http.Request, secret, spec string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), carriedKey{}, purchase{secret: secret, spec: spec}))
}

// carried hands back what a request to a token endpoint carried, and reports whether it was one.
func carried(r *http.Request) (purchase, bool) {
	// Report a request the proxy never saw
	if r == nil {
		return purchase{}, false
	}
	bought, ok := r.Context().Value(carriedKey{}).(purchase)
	return bought, ok
}

// exchange keeps every token the successful answer of a token endpoint hands back for the secret its request carried,
// in the top-level fields the endpoint's spec defines, under the secret, and rewrites the answer with a stand-in in
// place of each. A failed answer goes back as sent, as it holds no token. A successful one that fails to read whole,
// as JSON or a form, or lacks its token fails whole, so no token reaches the cage.
func (p *Proxy) exchange(resp *http.Response, entry string) error {
	bought, ok := carried(resp.Request)
	// Leave an answer as sent where it answers no request to a token endpoint, fails, or answers a HEAD
	if !ok || resp.StatusCode/100 != 2 || resp.Request.Method == http.MethodHead {
		return nil
	}
	src := resp.Body
	defer func() { _ = src.Close() }()
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	form := media == "application/x-www-form-urlencoded"
	// Turn away an answer that carries neither JSON nor a form
	if !form && media != "application/json" && !strings.HasSuffix(media, "+json") {
		return fmt.Errorf("%w: typed %q", errUnreadableExchange, media)
	}
	// Turn away a body in an encoding beyond the one the transport unpacks itself
	if enc := strings.ToLower(resp.Header.Get("Content-Encoding")); enc != "" && enc != "identity" {
		return fmt.Errorf("%w: encoded as %s", errUnreadableExchange, enc)
	}
	body, err := io.ReadAll(io.LimitReader(src, maxSwapBody+1))
	// Turn away an answer that breaks or outgrows the limit
	if err != nil || len(body) > maxSwapBody {
		return fmt.Errorf("%w: %w", errUnreadableExchange, cmp.Or(err, errBodyTooLarge))
	}
	a := &answer{keep: p.exchanged, entry: entry, secret: bought.secret, spec: tokenSpecs[bought.spec], issued: p.exchanged.now()}
	rewrite := rewriteJSON
	// Read a form pair by pair and every other answer as JSON
	if form {
		rewrite = rewriteForm
	}
	out, err := rewrite(body, a)
	// Turn away an answer that fails to read
	if err != nil {
		return fmt.Errorf("%w: %w", errUnreadableExchange, err)
	}
	// Turn away an answer that lacks the token its spec requires
	if !a.held {
		return fmt.Errorf("%w: no %s at its top", errUnreadableExchange, strings.Join(a.spec.required, " or "))
	}
	resp.Body = io.NopCloser(bytes.NewReader(out))
	resp.ContentLength = int64(len(out))
	resp.Header.Set("Content-Length", strconv.Itoa(len(out)))
	return nil
}

// answer keeps the tokens one answer hands back, one stand-in for each token, sets when its access tokens end, and
// notes whether it held a token its spec requires.
type answer struct {
	keep   *exchanges
	entry  string
	secret string
	spec   tokenSpec

	markers map[string]string
	access  []string
	issued  time.Time
	life    time.Duration
	held    bool
}

// holdsToken reports whether the spec defines a top-level field by the name as one that holds a token.
func (a *answer) holdsToken(name string) bool {
	return slices.Contains(a.spec.fields, name)
}

// standIn keeps the token the field names and hands back its stand-in. A required token too short to tell apart from
// chance fails the answer, as the proxy can keep it from the cage only whole. Any other value that short stays as sent,
// as it holds no token worth keeping and masking it would blot out its text everywhere.
func (a *answer) standIn(name, token string) (string, error) {
	required := slices.Contains(a.spec.required, name)
	// Turn away a required token too short to keep
	if required && len(token) < minCore {
		return "", fmt.Errorf("%w: %s", errShortToken, name)
	}
	// Note a token the spec requires
	if required {
		a.held = true
	}
	// Leave any other value too short to be a token as sent
	if len(token) < minCore {
		return token, nil
	}
	// Hand back the stand-in a token already holds
	if m, ok := a.markers[token]; ok {
		return m, nil
	}
	refresh := name == a.spec.refresh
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

// top reads a field at the top of the answer that bears on when its access tokens end: their lifetime or the moment
// they were issued.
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
	default:
		return
	}
	a.keep.end(a.entry, a.access, a.until())
}

// until is when the answer's access tokens end: their lifetime after the moment they were issued, the registry token
// spec's default for a registry's answer that names none, and no end for every other answer that names none.
func (a *answer) until() time.Time {
	// Set no end where neither the answer nor its spec names one
	if a.life == 0 && !a.spec.defaultLife {
		return time.Time{}
	}
	return a.issued.Add(cmp.Or(a.life, defaultTokenLife))
}
