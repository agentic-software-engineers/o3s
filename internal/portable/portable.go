// Package portable keeps what a home is made from in a folder of plain text, so a git repository can hold it and another
// machine can make the home again: its settings, its features with their options, its env, its projects and what its
// secrets may do.
package portable

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/rights"
)

// File is the file beside the settings that holds the rest of the home.
const File = "home.json"

// Home is what a folder keeps of a home.
type Home struct {
	// Settings are the home's settings, as its settings file holds them.
	Settings []byte `json:"-"`
	// Own is what the home keeps in its dev container config.
	home.Own

	Projects []Project `json:"projects"`
	// Rights are what each saved secret may do as the host read it, so a new home shows them before the secret is set
	// again.
	Rights map[string]rights.Rights `json:"rights,omitempty"`
}

// Project is a project of the home and where another machine clones it from.
type Project struct {
	// Name is the project as host/owner/name, which names its folder.
	Name string `json:"name"`
	// Remote is the address git clones it from, free of credentials.
	Remote string `json:"remote"`
}

// Read takes the settings and the dev container config's own part of the home in a folder, its projects left to the
// caller, since the cage holds them.
func Read(dir string) (Home, error) {
	settings, err := os.ReadFile(filepath.Join(dir, config.File))
	// Hand back settings that fail to read
	if err != nil {
		return Home{}, err
	}
	own, err := home.ReadOwn(dir)
	return Home{Settings: settings, Own: own, Projects: []Project{}}, err
}

// Write keeps the home in a folder, each file written in a single step for its owner alone.
func (h Home) Write(dir string) error {
	rest, err := json.MarshalIndent(h, "", "  ")
	// Hand back a home that fails to encode
	if err != nil {
		return fmt.Errorf("%s: %w", File, err)
	}
	// Hand back settings that stay unwritten
	if err := atomicfile.Write(filepath.Join(dir, config.File), h.Settings, 0o600); err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(dir, File), append(rest, '\n'), 0o600)
}

// TakeRights keeps the rights the record at the path holds for every secret the save carries a value of, leaving the
// rest to this machine.
func (h *Home) TakeRights(path string, s Secrets) error {
	held, err := rights.Load(path)
	// Hand back a record that fails to read
	if err != nil {
		return err
	}
	maps.DeleteFunc(held, func(name string, _ rights.Rights) bool { _, travels := s.Secrets[name]; return !travels })
	// Keep the rights where any secret's value travels with them
	if len(held) > 0 {
		h.Rights = held
	}
	return nil
}

// PutRights writes the saved rights into the record at the path, leaving out each secret this machine kept its own
// value of, whose rights the saved read never saw.
func (h Home) PutRights(path string, kept []string) error {
	put := maps.Clone(h.Rights)
	maps.DeleteFunc(put, func(name string, _ rights.Rights) bool { return slices.Contains(kept, name) })
	// Leave the record as it stands where nothing of it travels
	if len(put) == 0 {
		return nil
	}
	return rights.Write(path, put)
}
