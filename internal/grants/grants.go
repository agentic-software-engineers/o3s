// Package grants keeps the grants of a home's sign-ins on the host: the real tokens a token endpoint hands back, the
// stand-ins the cage holds in their place, and what the host needs to refresh them itself. Under passthrough it keeps
// a hash of each token alone, which lets the proxy recognize a token without holding it.
package grants

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// File is the name of the file that holds a home's grants, in the home's state folder on the host.
const File = "grants.json"

// The kinds of token a grant holds, apart from the keys an answer hands back under other names.
const (
	Access  = "access"
	Refresh = "refresh"
	ID      = "id"
)

// keyKind starts the kind of a token an answer hands back under another name, which the name follows.
const keyKind = "key:"

// FarLife is how long a stand-in claims to last, so a tool never refreshes on its own and the host refreshes the real
// token when a request finds it due.
const FarLife = 365 * 24 * time.Hour

// dueAhead is how long before its end the host refreshes an access token a request finds.
const dueAhead = 5 * time.Minute

// maxGrants is how many grants one sign-in keeps, the newest first.
const maxGrants = 8

var (
	// ErrUnknown marks a stand-in no grant of the home issued.
	ErrUnknown = errors.New("stand-in unknown to this home")
	// ErrForeign marks a stand-in of another sign-in than the one a request's binding carries.
	ErrForeign = errors.New("stand-in of another sign-in")
	// ErrEnded marks a grant whose refresh the token endpoint turned away, which a new sign-in replaces.
	ErrEnded = errors.New("sign-in ended, sign in again")
	// ErrMissing marks an answer that lacks the token its endpoint hands back.
	ErrMissing = errors.New("answer without its token")
)

// Exchange is what the host refreshes a grant with, taken from the request that bought it: the client's id and, where
// the client sent one, its secret, and whether the token endpoint reads JSON.
type Exchange struct {
	ClientID     string `json:"clientId,omitempty"`
	ClientSecret string `json:"clientSecret,omitempty"`
	JSON         bool   `json:"json,omitempty"`
}

// Grant is one sign-in's tokens from one token endpoint answer and the refreshes that followed it.
type Grant struct {
	// ID names the grant.
	ID string `json:"id"`
	// Name is the sign-in the grant belongs to.
	Name string `json:"name"`
	// Tokens are the real tokens by kind.
	Tokens map[string]string `json:"tokens"`
	// Until is when the access token ends, zero where its answer names no end.
	Until time.Time `json:"until,omitzero"`
	// StandIns are the kinds of the stand-ins the grant issued, by stand-in.
	StandIns map[string]string `json:"standIns"`
	// Current are the stand-ins each kind issued last, by kind, which a replayed answer carries.
	Current map[string]string `json:"current"`
	// Exchange is what the host refreshes the grant with.
	Exchange Exchange `json:"exchange"`
	// Answer is the latest answer of the token endpoint, which the host replays with the current stand-ins.
	Answer Answer `json:"answer"`
	// Scopes are what the grant may do, as the token endpoint named them last, a refresh that leaves them out keeping
	// the ones before, as RFC 6749 section 6 treats an omitted scope as the one granted at first.
	Scopes []string `json:"scopes,omitempty"`
	// ScopesNamed marks scopes a token endpoint's answer named, the scopes of a grant whose answers name none staying
	// unknown.
	ScopesNamed bool `json:"scopesNamed,omitempty"`
	// Ended marks a grant whose refresh the token endpoint turned away.
	Ended bool `json:"ended,omitempty"`
}

// Hash is the SHA-256 of a token a sign-in under passthrough received, with the end its answer named.
type Hash struct {
	SHA256 string    `json:"sha256"`
	Until  time.Time `json:"until,omitzero"`
}

// stored is the file's content.
type stored struct {
	Grants []Grant           `json:"grants"`
	Hashes map[string][]Hash `json:"hashes,omitempty"`
}

// Keep holds a home's grants in memory and in its file, which it writes in a single step after every change.
type Keep struct {
	path string
	now  func() time.Time

	mu      sync.Mutex
	s       stored
	flights map[string]chan struct{}
}

// Open reads the grants a file holds, an absent file holding none, and keeps them under the clock.
func Open(path string, now func() time.Time) (*Keep, error) {
	k := &Keep{path: path, now: now, flights: map[string]chan struct{}{}}
	s, err := read(path)
	// Hand back a file that fails to read
	if err != nil {
		return nil, err
	}
	k.s = s
	return k, nil
}

// read hands back what a file holds, and nothing for an absent file.
func read(path string) (stored, error) {
	data, err := os.ReadFile(path)
	// Read an absent file as one without grants
	if errors.Is(err, fs.ErrNotExist) {
		return stored{}, nil
	}
	// Hand back a file that fails to read
	if err != nil {
		return stored{}, err
	}
	var s stored
	// Hand back a file that holds no grants
	if err := json.Unmarshal(data, &s); err != nil {
		return stored{}, err
	}
	return s, nil
}

// SignedIn reports whether the file holds a grant of the sign-in that still runs, or a hash under passthrough that has
// yet to end.
func SignedIn(path, name string, now time.Time) bool {
	s, err := read(path)
	// Read a file that fails to read as holding no sign-in
	if err != nil {
		return false
	}
	// Report a grant of the sign-in that still runs
	if slices.ContainsFunc(s.Grants, func(g Grant) bool { return g.Name == name && !g.Ended }) {
		return true
	}
	return slices.ContainsFunc(s.Hashes[name], func(h Hash) bool { return h.Until.IsZero() || now.Before(h.Until) })
}

// commit writes the next grants in a single step, open to the owner alone, and keeps them once they are written, so
// a failed write leaves the grants as they were. It lets go of the refresh locks of grants that went. The caller holds
// the lock.
func (k *Keep) commit(next stored) error {
	data, err := json.Marshal(next)
	// Hand back grants that fail to encode
	if err != nil {
		return err
	}
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(filepath.Dir(k.path), 0o700); err != nil {
		return err
	}
	// Hand back grants that fail to write, keeping the ones written before
	if err := atomicfile.Write(k.path, data, 0o600); err != nil {
		return err
	}
	k.s = next
	maps.DeleteFunc(k.flights, func(id string, _ chan struct{}) bool {
		return !slices.ContainsFunc(next.Grants, func(g Grant) bool { return g.ID == id })
	})
	return nil
}

// clone hands back a copy of the grants that a change can build on while the kept ones stay as they are.
func (s stored) clone() stored {
	out := stored{Grants: slices.Clone(s.Grants)}
	// Copy the hashes of every sign-in where the file holds any
	if s.Hashes != nil {
		out.Hashes = make(map[string][]Hash, len(s.Hashes))
		// Copy each sign-in's hashes
		for name, hashes := range s.Hashes {
			out.Hashes[name] = slices.Clone(hashes)
		}
	}
	return out
}

// clone hands back a copy of the grant that a change can build on while the kept one stays as it is.
func (g Grant) clone() Grant {
	g.Tokens, g.StandIns, g.Current = maps.Clone(g.Tokens), maps.Clone(g.StandIns), maps.Clone(g.Current)
	return g
}

// Grant takes the answer a token endpoint handed back for a request that bought a new grant, keeps its tokens under
// the sign-in, and hands back the answer with a stand-in shaped like each token in its place. It writes the grant
// before it hands the answer back, and turns away an answer without an access token.
func (k *Keep) Grant(name string, ex Exchange, a Answer) ([]byte, error) {
	id, err := standin.New()
	// Hand back randomness that fails to draw
	if err != nil {
		return nil, err
	}
	g := Grant{ID: id, Name: name, Tokens: map[string]string{}, StandIns: map[string]string{}, Current: map[string]string{}, Exchange: ex}
	k.mu.Lock()
	defer k.mu.Unlock()
	out, err := k.take(&g, a)
	// Hand back an answer without an access token or whose stand-ins fail to draw
	if err != nil {
		return nil, err
	}
	next := k.s.clone()
	same := 0
	next.Grants = slices.DeleteFunc(append([]Grant{g}, next.Grants...), func(o Grant) bool {
		// Keep the newest grants of the sign-in alone
		if o.Name == name {
			same++
		}
		return o.Name == name && same > maxGrants
	})
	// Hand back a grant that fails to write, before its stand-ins go out
	if err := k.commit(next); err != nil {
		return nil, err
	}
	return out, nil
}

// Keys takes the answer of an endpoint that mints a key from a grant, for a request that carried the grant's stand-in,
// keeps the key the declared top-level field holds as one of the grant's keys, and hands back the answer with a fresh
// stand-in in its place. The stand-in of the key before stays good, and every older one goes. It writes the grant
// before it hands the answer back, and turns away a stand-in the home never issued and an answer without the declared
// field.
func (k *Keep) Keys(standIn, field string, a Answer) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	i := k.find(standIn)
	// Turn away a stand-in the home never issued
	if i < 0 {
		return nil, ErrUnknown
	}
	next := k.s.clone()
	g := next.Grants[i].clone()
	found := false
	out, err := k.renew(&g, func(mint func(kind, token string) (string, error)) ([]byte, error) {
		return a.render([]string{field}, func(field, token string) (string, error) {
			found = true
			kind := keyKind + field
			g.Tokens[kind] = token
			return mint(kind, token)
		}, nil)
	})
	// Hand back an answer that fails to read or whose stand-in fails to draw
	if err != nil {
		return nil, err
	}
	// Turn away an answer that lacks the declared field
	if !found {
		return nil, fmt.Errorf("%w: %s", ErrMissing, field)
	}
	next.Grants[i] = g
	// Hand back a key that fails to write, before its stand-in goes out
	if err := k.commit(next); err != nil {
		return nil, err
	}
	return out, nil
}

// take keeps a new grant's tokens, its end and the answer itself, and hands back the answer with a stand-in in place of
// each token and the stand-ins' long life in place of the real one. It turns away an answer without an access token.
// The caller holds the lock.
func (k *Keep) take(g *Grant, a Answer) ([]byte, error) {
	out, err := k.keep(g, a, func(field, token string) (string, error) {
		return k.issue(g, kindOf(field), token)
	}, func(float64) float64 { return FarLife.Seconds() })
	// Hand back an answer that fails to read or whose stand-ins fail to draw
	if err != nil {
		return nil, err
	}
	return out, nil
}

// refreshed keeps the tokens of a refresh the host made itself, their end and the answer, and keeps the stand-ins the
// cage holds, which now stand in for the new tokens. A token the answer leaves out keeps its earlier value, so a
// refresh that rotates no refresh token keeps the one before. It turns away an answer without an access token. The
// caller holds the lock.
func (k *Keep) refreshed(g *Grant, a Answer) error {
	_, err := k.keep(g, a, func(_, token string) (string, error) { return token, nil }, nil)
	return err
}

// keep takes the tokens and the end of a token endpoint's answer into the grant with the answer itself, and hands back
// the answer as token and life make of it. It turns away an answer without an access token. The caller holds the lock.
func (k *Keep) keep(g *Grant, a Answer, token func(field, value string) (string, error), life func(float64) float64) ([]byte, error) {
	issued := k.now()
	var lasts time.Duration
	access := false
	out, err := a.render(GrantFields, func(field, value string) (string, error) {
		kind := kindOf(field)
		access = access || kind == Access
		g.Tokens[kind] = value
		return token(field, value)
	}, func(seconds float64) float64 {
		lasts = time.Duration(seconds * float64(time.Second))
		// Hand the life on as it came where the caller keeps it
		if life == nil {
			return seconds
		}
		return life(seconds)
	})
	// Hand back an answer that fails to read
	if err != nil {
		return nil, err
	}
	// Turn away an answer that lacks an access token
	if !access {
		return nil, fmt.Errorf("%w: access_token", ErrMissing)
	}
	g.Until = time.Time{}
	// End the access token with the life the answer names
	if lasts > 0 {
		g.Until = issued.Add(lasts)
	}
	g.Answer = a
	// Take the scopes an answer names, and keep the ones before where it leaves them out
	if scopes, named := a.scopes(); named {
		g.Scopes, g.ScopesNamed = scopes, true
	}
	return out, nil
}

// issue draws a stand-in shaped like a token for the grant under its kind. The caller holds the lock.
func (k *Keep) issue(g *Grant, kind, token string) (string, error) {
	s, err := standin.ShapedUntil(token, k.now().Add(FarLife))
	// Hand back a stand-in that fails to draw
	if err != nil {
		return "", err
	}
	g.StandIns[s] = kind
	g.Current[kind] = s
	return s, nil
}

// Replay hands back the latest answer of the grant a refresh stand-in of the sign-in belongs to, with a fresh stand-in
// in place of each token and the stand-ins' long life, as the answer the host gives a refresh from the cage. The
// stand-ins the grant issued just before stay good for the requests still under way, and every older one goes. It
// writes the grant before it hands the answer back, and reports whether the home issued the stand-in.
func (k *Keep) Replay(name, refresh string) (Answer, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	i := k.find(refresh)
	// Report a refresh stand-in the home lacks, or one of another sign-in
	if i < 0 || k.s.Grants[i].Name != name {
		return Answer{}, false, nil
	}
	// Turn away a refresh of an ended grant, as the cage signs in again
	if k.s.Grants[i].Ended {
		return Answer{}, true, ErrEnded
	}
	next := k.s.clone()
	g := next.Grants[i].clone()
	out, err := k.renew(&g, func(mint func(kind, token string) (string, error)) ([]byte, error) {
		return g.Answer.render(GrantFields, func(field, _ string) (string, error) {
			kind := kindOf(field)
			return mint(kind, g.Tokens[kind])
		}, func(float64) float64 { return FarLife.Seconds() })
	})
	// Hand back an answer that fails to read or whose stand-ins fail to draw
	if err != nil {
		return Answer{}, true, err
	}
	next.Grants[i] = g
	// Hand back stand-ins that fail to write, before they go out
	if err := k.commit(next); err != nil {
		return Answer{}, true, err
	}
	return Answer{Media: g.Answer.Media, Body: out}, true, nil
}

// renew hands back what render makes with a fresh stand-in for each token it mints, and keeps in the grant the
// stand-ins each kind it minted issued just before, for the requests still under way, dropping every older one. The
// caller holds the lock.
func (k *Keep) renew(g *Grant, render func(mint func(kind, token string) (string, error)) ([]byte, error)) ([]byte, error) {
	before := maps.Clone(g.Current)
	minted := map[string]bool{}
	out, err := render(func(kind, token string) (string, error) {
		minted[kind] = true
		return k.issue(g, kind, token)
	})
	// Hand back an answer that fails to read or whose stand-ins fail to draw
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(g.StandIns, func(s, kind string) bool {
		return minted[kind] && g.Current[kind] != s && before[kind] != s
	})
	return out, nil
}

// Revoke drops the grant of the sign-in a text names by one of its stand-ins, and reports whether one did. A stand-in
// of another sign-in leaves that sign-in's grant alone.
func (k *Keep) Revoke(name, text string) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	next := k.s.clone()
	dropped := false
	// Drop the grant of every stand-in of the sign-in the text holds
	for _, c := range standin.Find(text) {
		i := slices.IndexFunc(next.Grants, func(g Grant) bool { return g.Name == name && holdsCore(g, c) })
		// Drop a grant of the sign-in the home holds
		if i >= 0 {
			next.Grants = slices.Delete(next.Grants, i, i+1)
			dropped = true
		}
	}
	// Leave the file alone where no grant dropped
	if !dropped {
		return false, nil
	}
	return true, k.commit(next)
}

// find hands back the index of the grant that issued a stand-in, -1 for none. The caller holds the lock.
func (k *Keep) find(standIn string) int {
	return slices.IndexFunc(k.s.Grants, func(g Grant) bool {
		_, ok := g.StandIns[standIn]
		return ok
	})
}

// findCore hands back the index of the grant that issued the stand-in a core names, -1 for none. The caller holds the
// lock.
func (k *Keep) findCore(c string) int {
	return slices.IndexFunc(k.s.Grants, func(g Grant) bool { return holdsCore(g, c) })
}

// holdsCore reports whether the grant issued the stand-in a core names.
func holdsCore(g Grant, c string) bool {
	// Look at every stand-in the grant issued
	for s := range g.StandIns {
		// Report the stand-in the core names
		if standin.Core(s) == c {
			return true
		}
	}
	return false
}

// StandIn is a stand-in a text holds, as the grant that issued it resolves it.
type StandIn struct {
	// Text is the stand-in as the text holds it.
	Text string
	// Name is the sign-in whose grant issued it, empty where none did.
	Name string
	// Ended marks a stand-in of a grant that ended.
	Ended bool
}

// Find hands back every stand-in a text holds, each with the sign-in that issued it.
func (k *Keep) Find(text string) []StandIn {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []StandIn
	// Resolve every core the text holds
	for _, c := range standin.Find(text) {
		i := k.findCore(c)
		// Name a stand-in the home lacks by its core alone
		if i < 0 {
			out = append(out, StandIn{Text: c})
			continue
		}
		g := k.s.Grants[i]
		// Take the whole stand-in the core belongs to
		for s := range g.StandIns {
			// Name the stand-in with its sign-in
			if standin.Core(s) == c {
				out = append(out, StandIn{Text: s, Name: g.Name, Ended: g.Ended})
			}
		}
	}
	return out
}

// Upstream refreshes a grant at its token endpoint with the real refresh token within the context and hands back the
// answer, or an error that reports whether the endpoint turned the refresh token away for good.
type Upstream func(ctx context.Context, ex Exchange, refresh string) (Answer, error)

// ErrRejected marks a refresh the token endpoint turned away for good, which ends the grant.
var ErrRejected = errors.New("refresh turned away")

// Resolve hands back the real token a stand-in of a sign-in stands in for. An access token at or near its end is
// refreshed first through upstream, one refresh at a time for each grant, and the grant is written before the token
// goes out. A request waits for a refresh another request runs while its own context lasts.
func (k *Keep) Resolve(ctx context.Context, name, s string, upstream Upstream) (string, error) {
	k.mu.Lock()
	g, err := k.lookup(name, s)
	// Hand back why a stand-in resolves to nothing, or a token that is still fresh
	if err != nil || !k.due(g, g.StandIns[s]) {
		k.mu.Unlock()
		return g.Tokens[g.StandIns[s]], err
	}
	flight := k.flight(g.ID)
	k.mu.Unlock()
	// Wait for the grant's refresh, or stop once the request ends
	select {
	case flight <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-flight }()
	k.mu.Lock()
	g, err = k.lookup(name, s)
	k.mu.Unlock()
	// Hand back a stand-in whose grant went or ended while the request waited, or a token another refresh renewed
	if err != nil || !k.due(g, g.StandIns[s]) {
		return g.Tokens[g.StandIns[s]], err
	}
	a, err := upstream(ctx, g.Exchange, g.Tokens[Refresh])
	k.mu.Lock()
	defer k.mu.Unlock()
	i := k.find(s)
	// Turn away a stand-in whose grant went while the refresh ran
	if i < 0 {
		return "", ErrUnknown
	}
	next := k.s.clone()
	g = next.Grants[i].clone()
	// End a grant whose refresh token the endpoint turned away for good
	if errors.Is(err, ErrRejected) {
		g.Ended = true
		next.Grants[i] = g
		return "", errors.Join(ErrEnded, k.commit(next))
	}
	// Hand back a refresh that failed for now
	if err != nil {
		return "", err
	}
	// Hand back an answer without an access token
	if err := k.refreshed(&g, a); err != nil {
		return "", err
	}
	next.Grants[i] = g
	// Hand back a grant that fails to write, before the new token goes out
	if err := k.commit(next); err != nil {
		return "", err
	}
	return g.Tokens[g.StandIns[s]], nil
}

// lookup hands back the grant of the sign-in that issued a stand-in, or why it resolves to nothing. The caller holds
// the lock.
func (k *Keep) lookup(name, s string) (Grant, error) {
	i := k.find(s)
	// Turn away a stand-in the home never issued, or one whose grant went
	if i < 0 {
		return Grant{}, ErrUnknown
	}
	g := k.s.Grants[i]
	// Turn away a stand-in of another sign-in, or one of an ended grant
	switch {
	case g.Name != name:
		return Grant{}, ErrForeign
	case g.Ended:
		return Grant{}, ErrEnded
	}
	return g, nil
}

// due reports whether a stand-in of the kind needs its grant refreshed first: an access token at or near its end, of a
// grant that holds a refresh token.
func (k *Keep) due(g Grant, kind string) bool {
	return kind == Access && !g.Until.IsZero() && !k.now().Before(g.Until.Add(-dueAhead)) && g.Tokens[Refresh] != ""
}

// flight hands back the slot that keeps a grant to one refresh at a time. The caller holds the lock.
func (k *Keep) flight(id string) chan struct{} {
	f, ok := k.flights[id]
	// Make the grant's slot on its first refresh
	if !ok {
		f = make(chan struct{}, 1)
		k.flights[id] = f
	}
	return f
}

// Tokens hands back the real tokens every grant of a sign-in holds, for masking in what comes back.
func (k *Keep) Tokens(name string) []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []string
	// Take every token of the sign-in's grants
	for _, g := range k.s.Grants {
		// Take the tokens of a grant of the sign-in
		if g.Name == name {
			// Take each token the grant holds
			for _, t := range g.Tokens {
				out = append(out, t)
			}
		}
	}
	return out
}

// Note keeps the hash of every token a passthrough answer hands back under the sign-in, with the end the answer names,
// and writes it before the answer goes on.
func (k *Keep) Note(name string, a Answer) error {
	issued := k.now()
	var sums []string
	var life time.Duration
	_, err := a.render(GrantFields, func(_, token string) (string, error) {
		sums = append(sums, sum(token))
		return token, nil
	}, func(seconds float64) float64 {
		life = time.Duration(seconds * float64(time.Second))
		return seconds
	})
	// Hand back an answer that fails to read
	if err != nil {
		return err
	}
	var until time.Time
	// End the hashes with the life the answer names
	if life > 0 {
		until = issued.Add(life)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	next := k.s.clone()
	// Start the hashes of a sign-in that holds none
	if next.Hashes == nil {
		next.Hashes = map[string][]Hash{}
	}
	// Keep the hash of every token
	for _, s := range sums {
		next.Hashes[name] = append(next.Hashes[name], Hash{SHA256: s, Until: until})
	}
	return k.commit(next)
}

// Holds reports whether a token's hash is among the live hashes of a sign-in under passthrough.
func (k *Keep) Holds(name, token string) bool {
	now := k.now()
	s := sum(token)
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.ContainsFunc(k.s.Hashes[name], func(h Hash) bool {
		return h.SHA256 == s && (h.Until.IsZero() || now.Before(h.Until))
	})
}

// Mode is how a sign-in runs: with stand-ins, its tokens passing through, or off.
type Mode int

// The modes of a sign-in.
const (
	Off Mode = iota
	Protected
	Passthrough
)

// Prune keeps what each sign-in's mode allows: grants for a sign-in with stand-ins, live hashes for one under
// passthrough, and nothing for one that is off or gone.
func (k *Keep) Prune(modes map[string]Mode) error {
	now := k.now()
	k.mu.Lock()
	defer k.mu.Unlock()
	next := k.s.clone()
	next.Grants = slices.DeleteFunc(next.Grants, func(g Grant) bool { return modes[g.Name] != Protected })
	changed := len(next.Grants) != len(k.s.Grants)
	// Keep the live hashes of every sign-in under passthrough alone
	for name, hashes := range next.Hashes {
		live := slices.DeleteFunc(hashes, func(h Hash) bool {
			return modes[name] != Passthrough || (!h.Until.IsZero() && !now.Before(h.Until))
		})
		// Note a sign-in whose hashes changed
		if len(live) != len(k.s.Hashes[name]) {
			changed = true
		}
		// Drop a sign-in left without hashes
		if len(live) == 0 {
			delete(next.Hashes, name)
			continue
		}
		next.Hashes[name] = live
	}
	// Leave the file alone where nothing changed
	if !changed {
		return nil
	}
	return k.commit(next)
}

// sum is the SHA-256 of a token in hex.
func sum(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
