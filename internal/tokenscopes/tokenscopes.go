// Package tokenscopes keeps the scopes a forge names for each of a home's secrets in the X-OAuth-Scopes header of its
// answers, which lists the scopes the token that made the request holds, as GitHub documents it in
// content/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps.md of github/docs at 4dc0c86. The proxy notes the
// header of each answer to a request that carried one secret, and the host process keeps the header's value, the host
// that answered and when it came in the home's state folder, the secret itself never among them.
package tokenscopes

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// File is the name of the record in a home's state folder.
const File = "scopes.json"

// Header is the header a forge names a token's scopes in.
const Header = "X-OAuth-Scopes"

// Seen is a secret's scopes as a host named them last in its answer to a request that carried the secret, and when
// that header first came.
type Seen struct {
	// Name is the secret's name.
	Name   string    `json:"name"`
	Host   string    `json:"host"`
	Header string    `json:"header"`
	Since  time.Time `json:"since"`
}

// Scopes are the scopes the header lists, each alone, and none where no header came.
func (s Seen) Scopes() []string {
	// Hand back none where no header came
	if s.Header == "" {
		return nil
	}
	return strings.FieldsFunc(s.Header, func(r rune) bool { return r == ',' || r == ' ' })
}

// Read hands back the scopes the record at the path holds, by secret and then by host, and none where it is yet to be
// written.
func Read(path string) ([]Seen, error) {
	data, err := os.ReadFile(path)
	// Read a record yet to be written as empty
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	// Hand back a record that fails to read
	if err != nil {
		return nil, err
	}
	var seen []Seen
	// Hand back a record that fails to decode
	if err := json.Unmarshal(data, &seen); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return seen, nil
}

// key names a secret's scopes as one host named them.
type key struct{ secret, host string }

// Record notes the scopes each host names for each secret, and writes its file whenever they change.
type Record struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
	seen map[key]Seen
}

// Open opens the record at the path, going on from the scopes it holds, with the clock that dates a new header. A
// record whose file fails to read opens empty beside the error, so the notes go on and the next write replaces it.
func Open(path string, now func() time.Time) (*Record, error) {
	seen, err := Read(path)
	r := &Record{path: path, now: now, seen: map[key]Seen{}}
	// Go on from every entry the record holds
	for _, s := range seen {
		r.seen[key{s.Name, s.Host}] = s
	}
	return r, err
}

// Note keeps the header a host answered a request that carried the secret with, dated now where it differs from the
// one that host named before, and writes the record once it changed.
func (r *Record) Note(secret, host, header string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := key{secret, host}
	// Leave the record as it stands where the header is the one the host named before
	if r.seen[k].Header == header {
		return nil
	}
	next := maps.Clone(r.seen)
	next[k] = Seen{Name: secret, Host: host, Header: header, Since: r.now()}
	entries := slices.SortedFunc(maps.Values(next), func(a, b Seen) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Host, b.Host))
	})
	data, err := json.Marshal(entries)
	// Hand back scopes that fail to encode
	if err != nil {
		return err
	}
	// Hand back a record that fails to write, keeping the scopes it held
	if err := atomicfile.Write(r.path, data, 0o600); err != nil {
		return err
	}
	r.seen = next
	return nil
}
