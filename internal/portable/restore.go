package portable

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"filippo.io/age"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/sops"
)

var (
	// ErrInvalid marks a folder that holds something other than what a save writes.
	ErrInvalid = errors.New("no saved home o3s can read")
	// ErrKey marks a key that leaves the secrets closed.
	ErrKey = errors.New("the key does not open the secrets")
)

// Load reads the home a folder keeps, and turns away a folder whose settings break a rule, whose file names something
// this o3s knows nothing of, or whose projects lead elsewhere than a save writes them.
func Load(dir string) (Home, error) {
	settings, err := os.ReadFile(filepath.Join(dir, config.File))
	// Hand back settings that fail to read
	if err != nil {
		return Home{}, fmt.Errorf("%w in %s: %w", ErrInvalid, dir, err)
	}
	// Turn away settings that break a rule
	if _, err := config.Load(dir); err != nil {
		return Home{}, err
	}
	rest, err := os.ReadFile(filepath.Join(dir, File))
	// Hand back a file that fails to read
	if err != nil {
		return Home{}, fmt.Errorf("%w in %s: %w", ErrInvalid, dir, err)
	}
	h := Home{Settings: settings}
	d := json.NewDecoder(bytes.NewReader(rest))
	d.DisallowUnknownFields()
	// Turn away a file of another form
	if err := d.Decode(&h); err != nil {
		return Home{}, fmt.Errorf("%w in %s: %s: %w", ErrInvalid, dir, File, err)
	}
	// Turn away features or variables of another form
	if err := h.Check(); err != nil {
		return Home{}, fmt.Errorf("%w in %s: %s: %w", ErrInvalid, dir, File, err)
	}
	// Check every project
	for _, p := range h.Projects {
		// Turn away a project that names another folder or address than a save writes
		if _, _, err := p.Repository(); err != nil {
			return Home{}, fmt.Errorf("%w in %s: %w", ErrInvalid, dir, err)
		}
	}
	return h, nil
}

// Repository is the project as the cage clones it, into the folder its name gives and from its remote, beside the
// repository the remote names, whose host the clone connects to.
func (p Project) Repository() (project.Repository, project.Repository, error) {
	repo, ok := project.At(project.Dir + "/" + p.Name)
	remote, clean := project.Remote(p.Remote)
	from, err := project.Parse(p.Remote)
	// Turn away a name or a remote of another form than a save writes
	if !ok || !clean || remote != p.Remote || err != nil {
		return project.Repository{}, project.Repository{}, fmt.Errorf("%w project %q from %q", project.ErrInvalid, p.Name, p.Remote)
	}
	repo.URL, repo.SSH = from.URL, from.SSH
	return repo, from, nil
}

// Config is the home's settings, apart from the choices each machine makes for itself: where the stack runs, and the
// AppArmor profile of the cage there.
func (h Home) Config() (config.Config, error) {
	c, err := config.Parse(h.Settings)
	c.Isolation, c.AppArmorProfile = "", ""
	return c, err
}

// Apply writes the home's settings and its own part of the dev container config into a new home's folder.
func (h Home) Apply(dir string) error {
	c, err := h.Config()
	// Hand back settings that fail to read
	if err != nil {
		return err
	}
	// Hand back settings that stay unwritten
	if err := c.Save(dir); err != nil {
		return err
	}
	return h.Put(dir)
}

// Sealed reports whether a folder holds secrets a key opens.
func Sealed(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, SecretsFile))
	return err == nil
}

// Open opens a folder's secrets with the private half of their key, and keeps those the home's settings name, so the
// file adds no other secret to this machine. It hands back the key for the saves to come.
func (h Home) Open(ctx context.Context, t sops.Tool, dir, identity string) (Secrets, Key, error) {
	id, err := age.ParseHybridIdentity(identity)
	// Turn away a text of another form, leaving the text itself out of the failure
	if err != nil {
		return Secrets{}, Key{}, fmt.Errorf("%w: want the line that starts with AGE-SECRET-KEY-PQ-1", ErrKey)
	}
	c, err := h.Config()
	// Hand back settings that fail to read
	if err != nil {
		return Secrets{}, Key{}, err
	}
	doc, err := os.ReadFile(filepath.Join(dir, SecretsFile))
	// Hand back secrets that fail to read
	if err != nil {
		return Secrets{}, Key{}, err
	}
	scratch, err := os.MkdirTemp("", "o3s-key-")
	// Hand back a scratch folder that fails to appear
	if err != nil {
		return Secrets{}, Key{}, err
	}
	defer os.RemoveAll(scratch)
	file := filepath.Join(scratch, "key")
	// Hand back a key file that stays unwritten
	if err := os.WriteFile(file, []byte(id.String()+"\n"), 0o600); err != nil {
		return Secrets{}, Key{}, err
	}
	plain, err := t.Decrypt(ctx, SecretsFile, doc, file)
	// Hand back secrets that stay closed
	if err != nil {
		return Secrets{}, Key{}, fmt.Errorf("%w: %w", ErrKey, err)
	}
	var s Secrets
	// Turn away secrets of another form, leaving their text out of the failure
	if err := json.Unmarshal(plain, &s); err != nil {
		return Secrets{}, Key{}, fmt.Errorf("%w: %s", ErrInvalid, SecretsFile)
	}
	names := named(c)
	maps.DeleteFunc(s.Secrets, func(name, _ string) bool { return !slices.Contains(names, name) })
	maps.DeleteFunc(s.Keys, func(name, _ string) bool {
		return !slices.ContainsFunc(c.Keys, func(k config.Key) bool { return k.Kind == config.KeyAge && k.Name == name })
	})
	return s, Key{Recipient: id.Recipient().String()}, nil
}

// Put stores the secrets in the secrets file's store and the keys in their folder, and names each one this machine
// holds with another value, which stays as it is, since other homes may use it.
func (s Secrets) Put(store *secrets.Store, keys string) ([]string, error) {
	var kept []string
	// Store every secret in order
	for _, name := range slices.Sorted(maps.Keys(s.Secrets)) {
		// Keep the value this machine holds
		if have, ok := store.Value(name); ok {
			// Name a value that differs
			if have != s.Secrets[name] {
				kept = append(kept, name)
			}
			continue
		}
		// Hand back a value the proxy would refuse
		if _, err := store.Set(name, s.Secrets[name]); err != nil {
			return nil, err
		}
	}
	// Keep every key in order
	for _, name := range slices.Sorted(maps.Keys(s.Keys)) {
		have, err := agekey.Identity(keys, name)
		// Add a key this machine lacks
		if errors.Is(err, agekey.ErrUnknown) {
			_, err = agekey.Add(keys, name, s.Keys[name])
			have = s.Keys[name]
		}
		// Hand back a key that fails to read or land
		if err != nil {
			return nil, err
		}
		// Name a key that differs
		if have != s.Keys[name] {
			kept = append(kept, name)
		}
	}
	return kept, nil
}
