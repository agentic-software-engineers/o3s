package home

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/tailscale/hujson"
)

// Own is the part of a dev container config that belongs to the home, each key as the home writes it, its comments
// aside. It holds the keys a refresh keeps.
type Own struct {
	Features     json.RawMessage `json:"features,omitempty"`
	ContainerEnv json.RawMessage `json:"containerEnv,omitempty"`
	InstallOrder json.RawMessage `json:"overrideFeatureInstallOrder,omitempty"`
}

// ReadOwn reads the part of the dev container config that belongs to the home in a folder.
func ReadOwn(dir string) (Own, error) {
	path := filepath.Join(dir, stackDir, configFile)
	data, err := os.ReadFile(path)
	// Hand back a config that fails to read
	if err != nil {
		return Own{}, err
	}
	plain, err := hujson.Standardize(data)
	// Hand back a config that fails to parse as JSON with comments
	if err != nil {
		return Own{}, fmt.Errorf("%s: %w", path, err)
	}
	var own Own
	// Hand back a config that holds no object
	if err := json.Unmarshal(plain, &own); err != nil {
		return Own{}, fmt.Errorf("%s: %w", path, err)
	}
	return own, nil
}

// EnvNames lists the variables the home sets in its config, sorted.
func (o Own) EnvNames() []string {
	var env map[string]json.RawMessage
	// Read an env of another form, which the dev container CLI turns away, as one without variables
	_ = json.Unmarshal(o.ContainerEnv, &env)
	return slices.Sorted(maps.Keys(env))
}
