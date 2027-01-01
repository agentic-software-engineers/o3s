// Package tokenscopes keeps the scopes a forge names for each of a home's secrets in the X-OAuth-Scopes header of its
// answers, which lists the scopes the token that made the request holds, as GitHub documents it in
// content/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps.md of github/docs at 4dc0c86. The proxy notes the
// header of each answer to a request that carried one secret, and the host process keeps the header's value and when
// it came in the home's state folder, the secret itself never among them.
package tokenscopes

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// File is the name of the record in a home's state folder.
const File = "scopes.json"

// Header is the header a forge names a token's scopes in.
const Header = "X-OAuth-Scopes"

// Seen is a secret's scopes as the forge named them last, and when that header first came.
type Seen struct {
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

// Read hands back the scopes the record at the path holds by secret, and none where it is yet to be written.
func Read(path string) (map[string]Seen, error) {
	data, err := os.ReadFile(path)
	// Read a record yet to be written as empty
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Seen{}, nil
	}
	// Hand back a record that fails to read
	if err != nil {
		return nil, err
	}
	seen := map[string]Seen{}
	// Hand back a record that fails to decode
	if err := json.Unmarshal(data, &seen); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return seen, nil
}

// Record notes the scopes the forge names for each secret, and writes its file whenever they change.
type Record struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
	seen map[string]Seen
}

// Open opens the record at the path, going on from the scopes it holds, with the clock that dates a new header. A
// record whose file fails to read opens empty beside the error, so the notes go on and the next write replaces it.
func Open(path string, now func() time.Time) (*Record, error) {
	seen, err := Read(path)
	// Start empty beside a file that fails to read
	if err != nil {
		seen = map[string]Seen{}
	}
	return &Record{path: path, now: now, seen: seen}, err
}

// Note keeps the header the forge answered a request that carried the secret with, dated now where it differs from the
// one before, and writes the record once it changed.
func (r *Record) Note(secret, header string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Leave the record as it stands where the header is the one it holds
	if r.seen[secret].Header == header {
		return nil
	}
	next := maps.Clone(r.seen)
	next[secret] = Seen{Header: header, Since: r.now()}
	data, err := json.Marshal(next)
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
