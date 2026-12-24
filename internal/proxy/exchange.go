package proxy

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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
)

// The fields of a token answer that hold a token, as the registry token spec and OAuth 2.0 (RFC 6749, section 5.1)
// name them.
const (
	tokenField   = "token"
	accessField  = "access_token"
	refreshField = "refresh_token"
)

// defaultTokenLife is how long an access token lasts where its answer names no lifetime, as the registry token spec
// sets it.
const defaultTokenLife = 60 * time.Second

// maxStandIns is how many stand-ins one entry keeps, the newest first.
const maxStandIns = 64

// maxExchangeBody is the largest token answer the proxy reads whole.
const maxExchangeBody = 1 << 20

// errUnreadableExchange reports a token answer the proxy fails to read, which it keeps from the cage.
var errUnreadableExchange = errors.New("token answer the proxy cannot read")

// carriedKey marks a request that carried the secret or a stand-in to the host.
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

// live hands back the entry's stand-ins as pairs of stand-in and token, dropping every one that ended or was bought
// with a secret other than the entry's own.
func (e *exchanges) live(entry, secret string) []string {
	now := e.now()
	e.mu.Lock()
	defer e.mu.Unlock()
	kept := slices.DeleteFunc(e.byEntry[entry], func(s standIn) bool {
		return s.secret != secret || (!s.until.IsZero() && !now.Before(s.until))
	})
	e.byEntry[entry] = kept
	pairs := make([]string, 0, 2*len(kept))
	// Pair each stand-in with its token
	for _, s := range kept {
		pairs = append(pairs, s.marker, s.token)
	}
	return pairs
}

// drop lets go of every stand-in under the entry.
func (e *exchanges) drop(entry string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.byEntry, entry)
}

// standInSites are the sites of the secret a stand-in goes back into: every one but the query and the client
// certificate.
func standInSites(sites []string) []string {
	return slices.DeleteFunc(slices.Clone(sites), func(s string) bool { return s == Query || s == Cert })
}

// markCarried notes on the request that it carries the secret or a stand-in, so its answer counts as an exchange.
func markCarried(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), carriedKey{}, true))
}

// carried reports whether a request carried the secret or a stand-in.
func carried(r *http.Request) bool {
	return r != nil && r.Context().Value(carriedKey{}) == true
}

// exchange keeps every token a successful JSON answer to a request that carried the secret hands back, and puts a
// stand-in in its place, wherever in the body it stands.
func (p *Proxy) exchange(resp *http.Response, entry, secret string) error {
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	// Leave an answer as sent where it answers a request without the secret, fails, or carries no JSON
	if !carried(resp.Request) || resp.StatusCode/100 != 2 || (media != "application/json" && !strings.HasSuffix(media, "+json")) {
		return nil
	}
	// Turn away a body in an encoding beyond the one the transport unpacks itself
	if enc := strings.ToLower(resp.Header.Get("Content-Encoding")); enc != "" && enc != "identity" {
		return fmt.Errorf("%w: encoded as %s", errUnreadableExchange, enc)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxExchangeBody+1))
	_ = resp.Body.Close()
	// Turn away a body that fails or outgrows the limit
	if err != nil || len(body) > maxExchangeBody {
		return fmt.Errorf("%w: over %d bytes", errUnreadableExchange, maxExchangeBody)
	}
	body, err = p.standIns(body, entry, secret)
	// Turn away a body whose tokens fail to stay on the host
	if err != nil {
		return err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	resp.Header.Del("Transfer-Encoding")
	return nil
}

// standIns keeps the tokens a JSON body holds under the entry and hands back the body with a stand-in for each token
// wherever it stands.
func (p *Proxy) standIns(body []byte, entry, secret string) ([]byte, error) {
	t := bytes.TrimSpace(body)
	// Leave an empty body as sent
	if len(t) == 0 {
		return body, nil
	}
	// Leave valid JSON other than an object as sent, as it names no token
	if t[0] != '{' && json.Valid(t) {
		return body, nil
	}
	var fields map[string]json.RawMessage
	// Turn away a body that fails to read as an object
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, fmt.Errorf("%w: %w", errUnreadableExchange, err)
	}
	accessUntil := p.accessUntil(fields)
	markers := map[string]string{}
	var pairs []string
	// Keep each token the answer names, one stand-in for each token however many fields name it
	for _, field := range []string{tokenField, accessField, refreshField} {
		var token string
		// Pass over a field that is absent, empty or other than text
		if json.Unmarshal(fields[field], &token) != nil || token == "" {
			continue
		}
		// Keep a token the first time a field names it
		if _, ok := markers[token]; !ok {
			until := accessUntil
			// Keep a refresh token until its secret changes or goes, as it has no end of its own
			if field == refreshField {
				until = time.Time{}
			}
			marker, err := p.exchanged.add(entry, secret, token, until)
			// Hand back a stand-in that fails to draw
			if err != nil {
				return nil, err
			}
			markers[token] = marker
			pairs = append(pairs, token, marker)
		}
		quoted, _ := json.Marshal(markers[token])
		fields[field] = quoted
	}
	// Leave an answer that names no token as sent
	if len(pairs) == 0 {
		return body, nil
	}
	out, err := json.Marshal(fields)
	// Hand back an object that fails to write
	if err != nil {
		return nil, err
	}
	return []byte(strings.NewReplacer(pairs...).Replace(string(out))), nil
}

// accessUntil is when the access token of a token answer ends: its lifetime after the moment it was issued, or after
// now where the answer names no moment, and the default lifetime where it names none.
func (p *Proxy) accessUntil(fields map[string]json.RawMessage) time.Time {
	from := p.exchanged.now()
	var issued time.Time
	// Count from the moment the answer names, where it names one
	if json.Unmarshal(fields["issued_at"], &issued) == nil && !issued.IsZero() {
		from = issued
	}
	var seconds float64
	// Take the lifetime the answer names, where it names a positive one
	if json.Unmarshal(fields["expires_in"], &seconds) == nil && seconds > 0 {
		return from.Add(time.Duration(seconds * float64(time.Second)))
	}
	return from.Add(defaultTokenLife)
}
