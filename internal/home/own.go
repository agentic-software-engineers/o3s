package home

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/tailscale/hujson"

	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
)

// Own is the part of a dev container config that belongs to the home, each key as the home writes it, its comments
// aside. It holds the keys a refresh keeps.
type Own struct {
	Features     json.RawMessage `json:"features,omitempty"`
	ContainerEnv json.RawMessage `json:"containerEnv,omitempty"`
	InstallOrder json.RawMessage `json:"overrideFeatureInstallOrder,omitempty"`
	Secrets      json.RawMessage `json:"secrets,omitempty"`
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

// Check turns away a part whose features, variables, install order or secrets take another form than the dev container
// CLI reads, so everything the part holds has a name to show.
func (o Own) Check() error {
	var features map[string]json.RawMessage
	var env map[string]string
	var order []string
	var secrets map[string]devcontainer.Secret
	// Read every key the part holds in its form
	for _, k := range []struct {
		name  string
		value json.RawMessage
		into  any
	}{{"features", o.Features, &features}, {"containerEnv", o.ContainerEnv, &env}, {"overrideFeatureInstallOrder", o.InstallOrder, &order}, {"secrets", o.Secrets, &secrets}} {
		// Leave a key the part lacks aside
		if len(k.value) == 0 {
			continue
		}
		// Turn away a value of another form
		if err := json.Unmarshal(k.value, k.into); err != nil {
			return fmt.Errorf("%s: %w", k.name, err)
		}
	}
	return nil
}

// Put puts the part that belongs to the home into the dev container config of the home in a folder, each key in the
// place of the one the config holds.
func (o Own) Put(dir string) error {
	path := filepath.Join(dir, stackDir, configFile)
	have, err := os.ReadFile(path)
	// Hand back a config that fails to read
	if err != nil {
		return err
	}
	own, err := json.MarshalIndent(o, "", "    ")
	// Hand back a part that fails to encode
	if err != nil {
		return err
	}
	merged, err := withHomeKeys(have, own)
	// Hand back a config that fails to merge
	if err != nil {
		return err
	}
	return writeFile(path, merged)
}

// EnvNames lists the variables the home sets in its config, sorted.
func (o Own) EnvNames() []string {
	return names(o.ContainerEnv)
}

// FeatureNames lists the features the home installs, sorted.
func (o Own) FeatureNames() []string {
	return names(o.Features)
}

// names lists the members of an object, sorted. It reads a value of another form, which the dev container CLI turns
// away, as an object without members.
func names(object json.RawMessage) []string {
	var members map[string]json.RawMessage
	_ = json.Unmarshal(object, &members)
	return slices.Sorted(maps.Keys(members))
}
