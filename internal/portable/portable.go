// Package portable keeps what a home is made from in a folder of plain text, so a git repository can hold it and another
// machine can make the home again: its settings, its features with their options, its env and its projects.
package portable

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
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
