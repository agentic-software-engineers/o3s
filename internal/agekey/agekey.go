// Package agekey keeps a home's age keys on the host, in o3s's own state, so the files they decrypt open on the host
// alone and the cage only ever holds their recipients.
package agekey

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"filippo.io/age"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// Kind is the kind of key this package keeps, as a feature's keys name it.
const Kind = "age"

// suffix ends the name of every key file, the way age's own key files end.
const suffix = ".txt"

var (
	// ErrExists marks a key name the home holds already.
	ErrExists = errors.New("key exists")
	// ErrUnknown marks a key name the home lacks.
	ErrUnknown = errors.New("unknown key")
	// ErrInvalid marks a key name or key file o3s fails to read.
	ErrInvalid = errors.New("invalid")
)

// Key is an age key of a home, by its name and the recipient that encrypts to it.
type Key struct {
	Name      string
	Recipient string
}

// Dir is the folder that holds a home's age keys, in the home's state on the host and apart from the files the home
// hands to its VM.
func Dir(home string) string {
	return filepath.Join(paths.Home(home), "keys", Kind)
}

// Path is the file of a key, in the format age's own tools write and read.
func Path(dir, name string) string {
	return filepath.Join(dir, name+suffix)
}

// Create makes a new age key under a name in a folder for its owner alone, and turns away a name the folder holds.
func Create(dir, name string) (Key, error) {
	// Turn away a name a job's policy fails to name
	if !config.IsKeyName(name) {
		return Key{}, fmt.Errorf("%w key name %q, want lowercase words joined by dashes", ErrInvalid, name)
	}
	file := Path(dir, name)
	// Turn away a name the folder holds already, so a key never gets replaced
	if _, err := os.Lstat(file); err == nil {
		return Key{}, fmt.Errorf("%w: %s", ErrExists, name)
	}
	// Hand back a folder that stays open to others
	if err := paths.Private(dir); err != nil {
		return Key{}, err
	}
	id, err := age.GenerateHybridIdentity()
	// Hand back a key that fails to come about
	if err != nil {
		return Key{}, err
	}
	k := Key{Name: name, Recipient: id.Recipient().String()}
	data := fmt.Sprintf("# public key: %s\n%s\n", k.Recipient, id)
	return k, atomicfile.Write(file, []byte(data), 0o600)
}

// Load reads a key of a folder by its name.
func Load(dir, name string) (Key, error) {
	data, err := os.ReadFile(Path(dir, name))
	// Name a key the folder lacks
	if errors.Is(err, fs.ErrNotExist) {
		return Key{}, fmt.Errorf("%w %s", ErrUnknown, name)
	}
	// Hand back a key file that fails to read
	if err != nil {
		return Key{}, err
	}
	ids, err := age.ParseIdentities(bytes.NewReader(data))
	// Hand back a key file that holds no single key
	if err != nil || len(ids) != 1 {
		return Key{}, fmt.Errorf("%w key file %s", ErrInvalid, Path(dir, name))
	}
	id, ok := ids[0].(*age.HybridIdentity)
	// Turn away a key of a kind o3s never makes
	if !ok {
		return Key{}, fmt.Errorf("%w key file %s", ErrInvalid, Path(dir, name))
	}
	return Key{Name: name, Recipient: id.Recipient().String()}, nil
}

// List reads every key of a folder in the order of their names, and none for a folder yet to exist.
func List(dir string) ([]Key, error) {
	entries, err := os.ReadDir(dir)
	// Start empty where the folder is yet to exist
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	// Hand back a folder that fails to read
	if err != nil {
		return nil, err
	}
	var keys []Key
	// Read every key file
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), suffix)
		// Skip anything but a key file
		if !ok || e.IsDir() {
			continue
		}
		k, err := Load(dir, name)
		// Hand back a key file that fails to read
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b Key) int { return strings.Compare(a.Name, b.Name) })
	return keys, nil
}
