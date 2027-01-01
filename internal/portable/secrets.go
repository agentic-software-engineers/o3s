package portable

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"filippo.io/age"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/sops"
)

// SecretsFile is the SOPS file beside the settings that holds the home's secrets and age keys, encrypted.
const SecretsFile = "secrets.sops.json" //nolint:gosec // the name of a file, no credential

// recipientFile is where a home's state on this machine holds the public half of the key its secrets are saved to. A
// save reads it there alone, so whoever writes to the folder leaves the next save's recipient as it is.
const recipientFile = "save.recipient"

// Secrets is what the home keeps secret: the values of the secrets it names, and the age keys its jobs decrypt with.
type Secrets struct {
	Keys    map[string]string `json:"keys"`
	Secrets map[string]string `json:"secrets"`
}

// ReadSecrets takes the value of every secret the home's settings name, leaving the user's other ones aside, and every
// age key the settings name.
func ReadSecrets(c config.Config, store secrets.Store, keys string) (Secrets, error) {
	s := Secrets{Keys: map[string]string{}, Secrets: map[string]string{}}
	// Take the value of every secret that holds one
	for _, name := range named(c) {
		// Keep a secret with a value
		if v, ok := store.Value(name); ok {
			s.Secrets[name] = v
		}
	}
	// Take every age key
	for _, k := range config.KeysOfKind(c.Keys, config.KeyAge) {
		identity, err := agekey.Identity(keys, k.Name)
		// Leave out a key this machine lacks
		if errors.Is(err, agekey.ErrUnknown) {
			continue
		}
		// Hand back a key that fails to read
		if err != nil {
			return Secrets{}, err
		}
		s.Keys[k.Name] = identity
	}
	return s, nil
}

// named lists the secrets the settings name, for the hosts in either phase and for the jobs, each once and sorted.
func named(c config.Config) []string {
	var names []string
	// Take the secrets the hosts carry in each phase
	for _, p := range config.Phases {
		names = append(names, c.BoundSecrets(p)...)
	}
	// Take the secrets and the plain values of every job
	for _, j := range c.Jobs {
		names = append(names, j.Plain...)
		// Take every secret the proxy swaps in for the job
		for _, b := range j.Secrets {
			names = append(names, b.Name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Empty reports whether the home keeps nothing secret.
func (s Secrets) Empty() bool {
	return len(s.Keys)+len(s.Secrets) == 0
}

// Write encrypts the secrets to a recipient into a folder's SOPS file, and takes an earlier save's file away where the
// home keeps nothing secret.
func (s Secrets) Write(ctx context.Context, t sops.Tool, dir, recipient string) error {
	path := filepath.Join(dir, SecretsFile)
	// Take the file of an earlier save away
	if s.Empty() {
		err := os.Remove(path)
		// Leave a folder that holds none as it is
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	plain, err := json.Marshal(s)
	// Hand back secrets that fail to encode
	if err != nil {
		return err
	}
	doc, err := t.Encrypt(ctx, SecretsFile, plain, recipient)
	// Hand back secrets SOPS fails to encrypt
	if err != nil {
		return err
	}
	return atomicfile.Write(path, doc, 0o600)
}

// Key is the key a home's secrets are saved to. Its private half shows once, where the key is made, and this machine
// keeps the public half alone.
type Key struct {
	Recipient string
	// Identity is the private half, and empty for a key made before.
	Identity string
}

// NewKey makes a key, a post-quantum one as o3s makes each of its age keys.
func NewKey() (Key, error) {
	id, err := age.GenerateHybridIdentity()
	// Hand back a key that fails to come about
	if err != nil {
		return Key{}, err
	}
	return Key{Recipient: id.Recipient().String(), Identity: id.String()}, nil
}

// LoadKey reads the public half of the key a home saved to before, and reports whether this machine holds one.
func LoadKey(home string) (Key, bool, error) {
	path := filepath.Join(paths.Home(home), recipientFile)
	data, err := os.ReadFile(path)
	// Report a home that is yet to save its secrets
	if errors.Is(err, fs.ErrNotExist) {
		return Key{}, false, nil
	}
	// Hand back a file that fails to read
	if err != nil {
		return Key{}, false, err
	}
	recipient := strings.TrimSpace(string(data))
	// Turn away a file that holds no recipient
	if _, err := age.ParseHybridRecipient(recipient); err != nil {
		return Key{}, false, fmt.Errorf("%s: %w", path, err)
	}
	return Key{Recipient: recipient}, true, nil
}

// Keep holds the key's public half in the home's state on this machine, for the saves to come.
func (k Key) Keep(home string) error {
	dir := paths.Home(home)
	// Hand back a folder that stays open to others
	if err := paths.Private(dir); err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(dir, recipientFile), []byte(k.Recipient+"\n"), 0o600)
}
