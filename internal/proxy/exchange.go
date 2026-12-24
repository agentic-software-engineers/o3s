package proxy

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The names of the fields that hold a token, in lower case without underscores, as the registry token spec, OAuth 2.0
// (RFC 6749, section 5.1) and OpenID Connect name them.
var tokenNames = []string{"token", "accesstoken", "refreshtoken", "idtoken"}

// refreshName is the name of the field that holds a refresh token, which has no end of its own.
const refreshName = "refreshtoken"

// defaultTokenLife is how long a registry's token lasts where its answer names no lifetime, as the registry token spec
// sets it.
const defaultTokenLife = 60 * time.Second

// maxStandIns is how many stand-ins one entry keeps, the newest first.
const maxStandIns = 64

// primeSize is how much of a token answer the proxy rewrites before it hands the answer on, so a short answer that
// breaks fails whole.
const primeSize = 32 << 10

// errUnreadableExchange reports a token answer the proxy fails to read, which it keeps from the cage.
var errUnreadableExchange = errors.New("token answer the proxy cannot read")

// carriedKey marks a request that carried a secret or a stand-in to the host, holding the secret.
type carriedKey struct{}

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
	b := make([]byte, 32)
	// Hand back randomness that fails to draw
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	marker := "o3s-" + hex.EncodeToString(b)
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

// markCarried notes on the request the secret it carries, itself or by a stand-in, so its answer counts as an exchange
// bought with that secret.
func markCarried(r *http.Request, secret string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), carriedKey{}, secret))
}

// carried hands back the secret a request carried, itself or by a stand-in, and reports whether it carried one.
func carried(r *http.Request) (string, bool) {
	// Report a request the proxy never saw
	if r == nil {
		return "", false
	}
	secret, ok := r.Context().Value(carriedKey{}).(string)
	return secret, ok
}

// exchange keeps every token a successful JSON or form-encoded answer to a request that carried a secret hands back,
// under the secret, and rewrites the answer as it streams with a stand-in in place of each. An answer that breaks
// before the proxy hands any of it on fails whole, and one that breaks later ends the connection.
func (p *Proxy) exchange(resp *http.Response, entry string) error {
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	form := media == "application/x-www-form-urlencoded"
	secret, ok := carried(resp.Request)
	// Leave an answer as sent where it answers a request without a secret, fails, carries no body, or carries neither
	// JSON nor a form
	if !ok || resp.StatusCode/100 != 2 || resp.Body == nil || resp.Body == http.NoBody ||
		resp.Request.Method == http.MethodHead || (!form && media != "application/json" && !strings.HasSuffix(media, "+json")) {
		return nil
	}
	// Turn away a body in an encoding beyond the one the transport unpacks itself
	if enc := strings.ToLower(resp.Header.Get("Content-Encoding")); enc != "" && enc != "identity" {
		return fmt.Errorf("%w: encoded as %s", errUnreadableExchange, enc)
	}
	a := &answer{keep: p.exchanged, entry: entry, secret: secret, issued: p.exchanged.now()}
	var rw *rewriter
	// Read a form pair by pair and every other answer as JSON
	if form {
		rw = newFormRewriter(resp.Body, a)
	} else {
		rw = newJSONRewriter(resp.Body, a)
	}
	// Fail the whole answer where it breaks before the proxy hands any of it on
	if err := rw.prime(primeSize); err != nil {
		_ = resp.Body.Close()
		return fmt.Errorf("%w: %w", errUnreadableExchange, err)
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

// answer keeps the tokens one answer hands back, one stand-in for each token, and sets when its access tokens end.
type answer struct {
	keep   *exchanges
	entry  string
	secret string

	markers  map[string]string
	access   []string
	issued   time.Time
	life     time.Duration
	registry bool
}

// tokenName reports whether a field's name, in any case and with or without underscores, names a token.
func tokenName(name string) bool {
	return slices.Contains(tokenNames, normalName(name))
}

// normalName is a field's name in lower case without underscores.
func normalName(name string) string {
	return strings.ReplaceAll(strings.ToLower(name), "_", "")
}

// standIn keeps the token the field names and hands back its stand-in. A value too short to tell apart from chance
// stays as sent, as it holds no token worth keeping and masking it would blot out its text everywhere.
func (a *answer) standIn(name, token string) (string, error) {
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
