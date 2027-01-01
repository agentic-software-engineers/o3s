// Package blocked keeps the names the cage asked for and the firewall refused as outside the allowlist, how often and
// when each was last refused, over the last thirty days. The host process notes every refusal and writes the record
// to the home's state folder a moment later, and the menu and o3s firewall read it from there, so a user allows a
// refused name from the list.
package blocked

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
const File = "blocked.json"

// SpanDays is how many days a refused name stays on the record after its last refusal, which the screens name.
const SpanDays = 30

// Span is how long a refused name stays on the record after its last refusal.
const Span = SpanDays * 24 * time.Hour

// WriteAfter is how long a note waits for the notes after it, so the record takes a burst of refusals in one write.
const WriteAfter = time.Second

// Name is a name the firewall refused, with how often and when it last did.
type Name struct {
	Name     string    `json:"name"`
	Attempts int64     `json:"attempts"`
	LastSeen time.Time `json:"lastSeen"`
}

// Read hands back the names of the record at the path refused within the span before now, the most recent first, and
// none where the record is yet to be written.
func Read(path string, now time.Time) ([]Name, error) {
	names, err := load(path)
	// Hand back a record that fails to read
	if err != nil {
		return nil, err
	}
	return recent(names, now), nil
}

// Record notes the names the firewall refuses and writes them to its file a moment after each burst of notes.
type Record struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
	// writing keeps one write at a time, so a later write of the names never lands before an earlier one.
	writing sync.Mutex
	names   map[string]Name
	pending *time.Timer
}

// Open opens the record at the path, going on from the names it holds, with the clock that ages its names out. A
// record whose file fails to read opens empty beside the error, so the refusals go on being noted and the next write
// replaces the file.
func Open(path string, now func() time.Time) (*Record, error) {
	names, err := load(path)
	byName := map[string]Name{}
	// Go on from every name the record holds
	for _, n := range names {
		byName[n.Name] = n
	}
	return &Record{path: path, now: now, names: byName}, err
}

// Note counts a refusal of the name at the time given, and writes the record once the notes of the moment are in.
func (r *Record) Note(name string, at time.Time) {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	// Leave out an ask that names nothing
	if name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.names[name]
	n.Name, n.Attempts = name, n.Attempts+1
	// Keep the latest refusal as the time the name was last seen
	if at.After(n.LastSeen) {
		n.LastSeen = at
	}
	r.names[name] = n
	// Write the record a moment later, where no write waits already
	if r.pending == nil {
		r.pending = time.AfterFunc(WriteAfter, func() { _ = r.write() })
	}
}

// Since hands back the names refused at or after the time, the most recent first, the ones whose write still waits
// among them.
func (r *Record) Since(t time.Time) []Name {
	r.mu.Lock()
	defer r.mu.Unlock()
	names := slices.DeleteFunc(slices.Collect(maps.Values(r.names)), func(n Name) bool { return n.LastSeen.Before(t) })
	return recent(names, r.now())
}

// Close writes the notes that wait for their write, and hands back whether that write failed, which leaves the file as
// it stands.
func (r *Record) Close() error {
	r.mu.Lock()
	// Call off the write that waits, which the close takes over
	if r.pending != nil {
		r.pending.Stop()
	}
	r.mu.Unlock()
	return r.write()
}

// write writes the names refused within the span to the file.
func (r *Record) write() error {
	r.writing.Lock()
	defer r.writing.Unlock()
	r.mu.Lock()
	r.pending = nil
	names := recent(slices.Collect(maps.Values(r.names)), r.now())
	r.names = map[string]Name{}
	// Keep the names refused within the span, the ones that aged out left off the record
	for _, n := range names {
		r.names[n.Name] = n
	}
	r.mu.Unlock()
	data, err := json.Marshal(names)
	// Hand back names that fail to encode
	if err != nil {
		return err
	}
	return atomicfile.Write(r.path, data, 0o600)
}

// load reads the names of the record at the path, none where it is yet to be written.
func load(path string) ([]Name, error) {
	data, err := os.ReadFile(path)
	// Read a record yet to be written as empty
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	// Hand back a record that fails to read
	if err != nil {
		return nil, err
	}
	var names []Name
	// Hand back a record that fails to decode
	if err := json.Unmarshal(data, &names); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return names, nil
}

// recent keeps the names refused within the span before now, the most recent first and by name where two tie.
func recent(names []Name, now time.Time) []Name {
	kept := slices.DeleteFunc(slices.Clone(names), func(n Name) bool { return now.Sub(n.LastSeen) > Span })
	slices.SortFunc(kept, func(a, b Name) int {
		return cmp.Or(b.LastSeen.Compare(a.LastSeen), strings.Compare(a.Name, b.Name))
	})
	return kept
}
