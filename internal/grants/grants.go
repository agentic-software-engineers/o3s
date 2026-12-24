// Package grants keeps the grants of a home's sign-ins on the host: the real tokens a token endpoint hands back, the
// stand-ins the cage holds in their place, and what the host needs to refresh them itself. Under passthrough it keeps
// a hash of each token alone, which lets the proxy recognize a token without holding it.
package grants

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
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
	flights map[string]*sync.Mutex
}

// Open reads the grants a file holds, an absent file holding none, and keeps them under the clock.
func Open(path string, now func() time.Time) (*Keep, error) {
	k := &Keep{path: path, now: now, flights: map[string]*sync.Mutex{}}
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

// save writes the grants in a single step, open to the owner alone. The caller holds the lock.
func (k *Keep) save() error {
	data, err := json.Marshal(k.s)
	// Hand back grants that fail to encode
	if err != nil {
		return err
	}
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(filepath.Dir(k.path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(k.path, data, 0o600)
}

// Grant takes the answer a token endpoint handed back for a request that bought a new grant, keeps its tokens under
// the sign-in, and hands back the answer with a stand-in shaped like each token in its place. It writes the grant
// before it hands the answer back.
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
	// Hand back an answer whose stand-ins fail to draw
	if err != nil {
		return nil, err
	}
	kept := append([]Grant{g}, k.s.Grants...)
	same := 0
	k.s.Grants = slices.DeleteFunc(kept, func(o Grant) bool {
		// Keep the newest grants of the sign-in alone
		if o.Name == name {
			same++
		}
		return o.Name == name && same > maxGrants
	})
	return out, k.save()
}

// Keys takes the answer to a request that carried a stand-in of a grant, keeps the tokens it hands back as the grant's
// keys, and hands back the answer with a stand-in in place of each. It writes the grant before it hands the answer
// back. An answer to a request whose stand-in the home lacks goes back as it came.
func (k *Keep) Keys(standIn string, a Answer) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	i := k.find(standIn)
	// Hand back the answer as it came where no grant issued the stand-in
	if i < 0 {
		return a.Body, nil
	}
	g := k.s.Grants[i]
	out, err := a.render(func(field, token string) (string, error) {
		kind := kindOf(field)
		// Keep a token under a grant's own kind as a key apart from the grant's tokens
		if kind == Access || kind == Refresh || kind == ID {
			kind = keyKind + field
		}
		g.Tokens[kind] = token
		return k.issue(&g, kind, token)
	}, nil)
	// Hand back an answer whose stand-ins fail to draw
	if err != nil {
		return nil, err
	}
	k.s.Grants[i] = g
	return out, k.save()
}

// take keeps an answer's tokens in the grant, its end and the answer itself, and hands back the answer with a stand-in
// in place of each token and the stand-ins' long life in place of the real one. The caller holds the lock.
func (k *Keep) take(g *Grant, a Answer) ([]byte, error) {
	issued := k.now()
	var life time.Duration
	out, err := a.render(func(field, token string) (string, error) {
		kind := kindOf(field)
		g.Tokens[kind] = token
		return k.issue(g, kind, token)
	}, func(seconds float64) float64 {
		life = time.Duration(seconds * float64(time.Second))
		return FarLife.Seconds()
	})
	// Hand back an answer whose stand-ins fail to draw
	if err != nil {
		return nil, err
	}
	g.Until = time.Time{}
	// End the access token with the life the answer names
	if life > 0 {
		g.Until = issued.Add(life)
	}
	g.Answer = a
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

// Replay hands back the latest answer of the grant a refresh stand-in belongs to, with the grant's newest stand-in in
// place of each token and the stand-ins' long life, as the answer the host gives a refresh from the cage. It reports
// whether the home issued the stand-in.
func (k *Keep) Replay(name, refresh string) (Answer, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	i := k.find(refresh)
	// Report a refresh stand-in the home lacks, or one of another sign-in
	if i < 0 || k.s.Grants[i].Name != name {
		return Answer{}, false, nil
	}
	g := k.s.Grants[i]
	// Turn away a refresh of an ended grant, as the cage signs in again
	if g.Ended {
		return Answer{}, true, ErrEnded
	}
	out, err := g.Answer.render(func(field, _ string) (string, error) {
		return g.Current[kindOf(field)], nil
	}, func(float64) float64 { return FarLife.Seconds() })
	return Answer{Media: g.Answer.Media, Body: out}, true, err
}

// Revoke drops the grant a text names by one of its stand-ins, and reports whether one did.
func (k *Keep) Revoke(text string) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	dropped := false
	// Drop the grant of every stand-in the text holds
	for _, c := range standin.Find(text) {
		i := k.findCore(c)
		// Drop a grant the home holds
		if i >= 0 {
			k.s.Grants = slices.Delete(k.s.Grants, i, i+1)
			dropped = true
		}
	}
	// Leave the file alone where no grant dropped
	if !dropped {
		return false, nil
	}
	return true, k.save()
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
	return slices.IndexFunc(k.s.Grants, func(g Grant) bool {
		// Look at every stand-in the grant issued
		for s := range g.StandIns {
			// Report the stand-in the core names
			if standin.Core(s) == c {
				return true
			}
		}
		return false
	})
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

// Upstream refreshes a grant at its token endpoint with the real refresh token and hands back the answer, or an error
// that reports whether the endpoint turned the refresh token away for good.
type Upstream func(ex Exchange, refresh string) (Answer, error)

// ErrRejected marks a refresh the token endpoint turned away for good, which ends the grant.
var ErrRejected = errors.New("refresh turned away")

// Resolve hands back the real token a stand-in of a sign-in stands in for. An access token at or near its end is
// refreshed first through upstream, one refresh at a time for each grant, and the grant is written before the token
// goes out.
func (k *Keep) Resolve(name, s string, upstream Upstream) (string, error) {
	k.mu.Lock()
	i := k.find(s)
	// Turn away a stand-in the home never issued
	if i < 0 {
		k.mu.Unlock()
		return "", ErrUnknown
	}
	g := k.s.Grants[i]
	flight := k.flight(g.ID)
	k.mu.Unlock()
	// Turn away a stand-in of another sign-in
	if g.Name != name {
		return "", ErrForeign
	}
	flight.Lock()
	defer flight.Unlock()
	k.mu.Lock()
	defer k.mu.Unlock()
	i = k.find(s)
	// Turn away a stand-in whose grant went in the meantime
	if i < 0 {
		return "", ErrUnknown
	}
	g = k.s.Grants[i]
	kind := g.StandIns[s]
	// Turn away a stand-in of an ended grant
	if g.Ended {
		return "", ErrEnded
	}
	// Refresh an access token that is due, where the grant holds a refresh token
	if kind == Access && !g.Until.IsZero() && !k.now().Before(g.Until.Add(-dueAhead)) && g.Tokens[Refresh] != "" {
		k.mu.Unlock()
		a, err := upstream(g.Exchange, g.Tokens[Refresh])
		k.mu.Lock()
		i = k.find(s)
		// Turn away a stand-in whose grant went while the refresh ran
		if i < 0 {
			return "", ErrUnknown
		}
		g = k.s.Grants[i]
		// End a grant whose refresh token the endpoint turned away for good
		if errors.Is(err, ErrRejected) {
			g.Ended = true
			k.s.Grants[i] = g
			return "", errors.Join(ErrEnded, k.save())
		}
		// Hand back a refresh that failed for now
		if err != nil {
			return "", err
		}
		// Keep the grant's refresh token where the answer hands back none
		kept := g.Tokens[Refresh]
		// Hand back an answer whose stand-ins fail to draw
		if _, err := k.take(&g, a); err != nil {
			return "", err
		}
		// Keep the earlier refresh token where the answer rotated none
		if _, ok := g.Tokens[Refresh]; !ok || g.Tokens[Refresh] == "" {
			g.Tokens[Refresh] = kept
		}
		k.s.Grants[i] = g
		// Hand back a grant that fails to write, before the new token goes out
		if err := k.save(); err != nil {
			return "", err
		}
	}
	return g.Tokens[kind], nil
}

// flight hands back the lock that keeps a grant to one refresh at a time. The caller holds the lock.
func (k *Keep) flight(id string) *sync.Mutex {
	f, ok := k.flights[id]
	// Make the grant's lock on its first refresh
	if !ok {
		f = &sync.Mutex{}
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
	_, err := a.render(func(_, token string) (string, error) {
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
	// Start the hashes of a sign-in that holds none
	if k.s.Hashes == nil {
		k.s.Hashes = map[string][]Hash{}
	}
	// Keep the hash of every token
	for _, s := range sums {
		k.s.Hashes[name] = append(k.s.Hashes[name], Hash{SHA256: s, Until: until})
	}
	return k.save()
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
	before := len(k.s.Grants)
	k.s.Grants = slices.DeleteFunc(k.s.Grants, func(g Grant) bool { return modes[g.Name] != Protected })
	changed := len(k.s.Grants) != before
	// Keep the live hashes of every sign-in under passthrough alone
	for name, hashes := range k.s.Hashes {
		live := slices.DeleteFunc(slices.Clone(hashes), func(h Hash) bool {
			return modes[name] != Passthrough || (!h.Until.IsZero() && !now.Before(h.Until))
		})
		// Note a sign-in whose hashes changed
		if len(live) != len(hashes) {
			changed = true
		}
		// Drop a sign-in left without hashes
		if len(live) == 0 {
			delete(k.s.Hashes, name)
			continue
		}
		k.s.Hashes[name] = live
	}
	// Leave the file alone where nothing changed
	if !changed {
		return nil
	}
	return k.save()
}

// sum is the SHA-256 of a token in hex.
func sum(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
