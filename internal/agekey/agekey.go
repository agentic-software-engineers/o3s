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

// Names reads the names of the keys in a folder, in order, none for a folder that holds no keys yet.
func Names(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	// Name no keys for a home that holds none yet
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	// Hand back a folder that fails to read
	if err != nil {
		return nil, err
	}
	var names []string
	// Take the name of every key file
	for _, e := range entries {
		// Keep a file that holds a key
		if name, ok := strings.CutSuffix(e.Name(), suffix); ok && e.Type().IsRegular() {
			names = append(names, name)
		}
	}
	return names, nil
}

// Create makes a new age key under a name in a folder for its owner alone, and turns away a name the folder holds.
func Create(dir, name string) (Key, error) {
	id, err := age.GenerateHybridIdentity()
	// Hand back a key that fails to come about
	if err != nil {
		return Key{}, err
	}
	return put(dir, name, id)
}

// Add keeps a key made before, given by its private half, under a name in a folder as Create keeps a new one.
func Add(dir, name, identity string) (Key, error) {
	id, err := age.ParseHybridIdentity(identity)
	// Turn away a text that holds no key of o3s's kind, leaving the text itself out of the failure
	if err != nil {
		return Key{}, fmt.Errorf("%w key for %s", ErrInvalid, name)
	}
	return put(dir, name, id)
}

// put writes a key under a name into a folder for its owner alone, and turns away a name the folder holds.
func put(dir, name string, id *age.HybridIdentity) (Key, error) {
	// Turn away a name a job's policy fails to name
	if !config.IsKeyName(name) {
		return Key{}, fmt.Errorf("%w key name %q, want lowercase words joined by dashes", ErrInvalid, name)
	}
	file := Path(dir, name)
	// Turn away a name the folder holds already, so every key stays as it was made
	if _, err := os.Lstat(file); err == nil {
		return Key{}, fmt.Errorf("%w: %s", ErrExists, name)
	}
	// Hand back a folder that stays open to others
	if err := paths.Private(dir); err != nil {
		return Key{}, err
	}
	k := Key{Name: name, Recipient: id.Recipient().String()}
	data := fmt.Sprintf("# public key: %s\n%s\n", k.Recipient, id)
	return k, atomicfile.Write(file, []byte(data), 0o600)
}

// Load reads a key of a folder by its name.
func Load(dir, name string) (Key, error) {
	id, err := read(dir, name)
	// Hand back a key that fails to read
	if err != nil {
		return Key{}, err
	}
	return Key{Name: name, Recipient: id.Recipient().String()}, nil
}

// Identity reads the private half of a key of a folder by its name, as one line.
func Identity(dir, name string) (string, error) {
	id, err := read(dir, name)
	// Hand back a key that fails to read
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// read reads the one key in the file a folder holds under a name.
func read(dir, name string) (*age.HybridIdentity, error) {
	data, err := os.ReadFile(Path(dir, name))
	// Name a key the folder lacks
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w %s", ErrUnknown, name)
	}
	// Hand back a key file that fails to read
	if err != nil {
		return nil, err
	}
	ids, err := age.ParseIdentities(bytes.NewReader(data))
	// Hand back a key file that holds no single key
	if err != nil || len(ids) != 1 {
		return nil, fmt.Errorf("%w key file %s", ErrInvalid, Path(dir, name))
	}
	id, ok := ids[0].(*age.HybridIdentity)
	// Turn away a key of a kind apart from the post-quantum keys o3s makes
	if !ok {
		return nil, fmt.Errorf("%w key file %s", ErrInvalid, Path(dir, name))
	}
	return id, nil
}
