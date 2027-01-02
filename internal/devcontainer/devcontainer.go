// Package devcontainer edits the features, env and secrets in an o3s home's dev container config and
// keeps every comment and the layout the user gave it.
package devcontainer

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/tailscale/hujson"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// File is where an o3s home keeps its dev container config.
const File = ".devcontainer/devcontainer.json"

// Config is a dev container config as its file holds it.
type Config struct {
	v hujson.Value
}

// Load reads the dev container config of an o3s home.
func Load(home string) (*Config, error) {
	data, err := os.ReadFile(filepath.Join(home, File))
	// Hand back a config that fails to read
	if err != nil {
		return nil, err
	}
	v, err := hujson.Parse(data)
	// Hand back a config that fails to parse as JSON with comments
	if err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	// Turn away a config that lacks an object
	if _, ok := v.Value.(*hujson.Object); !ok {
		return nil, fmt.Errorf("%s holds no object", File)
	}
	return &Config{v: v}, nil
}

// Save writes the config back into the o3s home in a single step.
func (c *Config) Save(home string) error {
	return atomicfile.Write(filepath.Join(home, File), c.v.Pack(), 0o644)
}

// Features lists the features the config names, in its order.
func (c *Config) Features() []string {
	o := c.find("features")
	var keys []string
	// Take every feature's name
	for _, m := range o.Members {
		keys = append(keys, name(m))
	}
	return keys
}

// SetFeature names a feature with its options, in the place of any tag of the same package, keeping the options it already holds that the new ones leave out.
func (c *Config) SetFeature(pkg, key string, options map[string]any) {
	merged := c.FeatureOptions(pkg)
	maps.Copy(merged, options)
	c.set("features", func(m hujson.ObjectMember) bool { return samePackage(name(m), pkg) }, key, merged)
}

// FeatureOptions hands back the options a feature holds whatever its tag, and an empty set for a feature the config
// lacks.
func (c *Config) FeatureOptions(pkg string) map[string]any {
	options := map[string]any{}
	// Read the options of the feature of that package
	for _, m := range c.find("features").Members {
		// Take the options of the matching feature
		if samePackage(name(m), pkg) {
			v := m.Value.Clone()
			v.Standardize()
			_ = json.Unmarshal(v.Pack(), &options)
		}
	}
	return options
}

// RemoveFeature drops a feature whatever its tag and reports whether the config named it.
func (c *Config) RemoveFeature(pkg string) bool {
	return c.remove("features", func(m hujson.ObjectMember) bool { return samePackage(name(m), pkg) })
}

// RetagFeature names a feature under another tag, keeps its options, and reports whether the config named it.
func (c *Config) RetagFeature(pkg, key string) bool {
	o := c.find("features")
	// Find the feature whatever its tag
	for i, m := range o.Members {
		// Give it the new name and leave its options as they are
		if samePackage(name(m), pkg) {
			o.Members[i].Name.Value = hujson.String(key)
			return true
		}
	}
	return false
}

// Env hands back the value the config gives a variable, and whether it sets one.
func (c *Config) Env(key string) (string, bool) {
	// Find the variable among the container's env
	for _, m := range c.find("containerEnv").Members {
		// Take the value of a variable set as a string
		if l, ok := m.Value.Value.(hujson.Literal); ok && name(m) == key && l.Kind() == '"' {
			return l.String(), true
		}
	}
	return "", false
}

// SetEnv sets a variable every process in the cage runs with.
func (c *Config) SetEnv(key, value string) {
	c.set("containerEnv", func(m hujson.ObjectMember) bool { return name(m) == key }, key, value)
}

// RemoveEnv drops a variable and reports whether the config set it.
func (c *Config) RemoveEnv(key string) bool {
	return c.remove("containerEnv", func(m hujson.ObjectMember) bool { return name(m) == key })
}

// Secret is what the Dev Container spec's secrets block names of a secret: what it is for and the page that tells how
// to get it, which o3s takes as the page that renews it.
type Secret struct {
	Description      string `json:"description,omitempty"`
	DocumentationURL string `json:"documentationUrl,omitempty"`
}

// Secret hands back what the config names of a secret, and whether it names the secret.
func (c *Config) Secret(key string) (Secret, bool) {
	// Find the secret in the secrets block
	for _, m := range c.find("secrets").Members {
		// Take the entry of the secret
		if name(m) == key {
			v := m.Value.Clone()
			v.Standardize()
			var s Secret
			_ = json.Unmarshal(v.Pack(), &s)
			return s, true
		}
	}
	return Secret{}, false
}

// SetSecret names what a secret is for and where to renew it, in the place of what the config named of it.
func (c *Config) SetSecret(key string, s Secret) {
	c.set("secrets", func(m hujson.ObjectMember) bool { return name(m) == key }, key, s)
}

// RemoveSecret drops a secret from the secrets block and reports whether the config named it.
func (c *Config) RemoveSecret(key string) bool {
	return c.remove("secrets", func(m hujson.ObjectMember) bool { return name(m) == key })
}

// set gives the first member that matches a new name and value, or appends one in the object's layout.
func (c *Config) set(object string, match func(hujson.ObjectMember) bool, key string, value any) {
	o := c.object(object)
	indent := c.unit() + c.unit()
	v := literal(value, indent, c.unit())
	// Take the place of the member that matches
	for i, m := range o.Members {
		// Keep the comments around the member it replaces
		if match(m) {
			o.Members[i].Name.Value = hujson.String(key)
			v.BeforeExtra, v.AfterExtra = m.Value.BeforeExtra, m.Value.AfterExtra
			o.Members[i].Value = v
			return
		}
	}
	appendMember(o, key, v, indent, c.unit())
}

// remove drops the first member that matches and reports whether one did.
func (c *Config) remove(object string, match func(hujson.ObjectMember) bool) bool {
	o := c.find(object)
	// Find the member that matches
	for i, m := range o.Members {
		// Drop it, and close the object where it was the sole member
		if match(m) {
			o.Members = append(o.Members[:i], o.Members[i+1:]...)
			// Close an emptied object on the line it opens
			if len(o.Members) == 0 {
				o.AfterExtra = nil
			}
			return true
		}
	}
	return false
}

// object finds a top-level object of the config and adds it where the config lacks it.
func (c *Config) object(key string) *hujson.Object {
	root := c.v.Value.(*hujson.Object)
	// Take the object the config already holds
	for _, m := range root.Members {
		// Take the object of that name
		if o, ok := m.Value.Value.(*hujson.Object); ok && name(m) == key {
			return o
		}
	}
	o := &hujson.Object{}
	appendMember(root, key, hujson.Value{Value: o}, c.unit(), "")
	return o
}

// find hands back a top-level object of the config, and an empty one where the config lacks it.
func (c *Config) find(key string) *hujson.Object {
	// Look at every top-level member
	for _, m := range c.v.Value.(*hujson.Object).Members {
		// Take the object of that name
		if o, ok := m.Value.Value.(*hujson.Object); ok && name(m) == key {
			return o
		}
	}
	return &hujson.Object{}
}

// unit is the indent the config's top-level members carry, four spaces where it lacks one.
func (c *Config) unit() string {
	root := c.v.Value.(*hujson.Object)
	// Take the indent of the first top-level member
	if len(root.Members) > 0 {
		before := string(root.Members[0].Name.BeforeExtra)
		// Measure the indent on the member's own line
		if _, indent, ok := strings.CutLast(before, "\n"); ok {
			return indent
		}
	}
	return "    "
}

// appendMember adds a member at the end of an object, on its own line at the given indent.
func appendMember(o *hujson.Object, key string, v hujson.Value, indent, unit string) {
	v.BeforeExtra = hujson.Extra(" ")
	m := hujson.ObjectMember{Name: hujson.Value{BeforeExtra: hujson.Extra("\n" + indent), Value: hujson.String(key)}, Value: v}
	// Close the object on its own line where it was empty
	if len(o.Members) == 0 && len(o.AfterExtra) == 0 {
		o.AfterExtra = hujson.Extra("\n" + strings.TrimSuffix(indent, unit))
	}
	// Keep a trailing comma where the object ends in one
	if n := len(o.Members); n > 0 && o.Members[n-1].Value.AfterExtra != nil {
		v.AfterExtra = hujson.Extra{}
		m.Value = v
	}
	o.Members = append(o.Members, m)
}

// literal writes a value as JSON laid out at the given indent.
func literal(value any, indent, unit string) hujson.Value {
	data, err := json.MarshalIndent(value, indent, unit)
	// Fall back to an empty string for a value JSON fails to hold, while JSON always holds strings and string maps
	if err != nil {
		data = []byte(`""`)
	}
	v, err := hujson.Parse(data)
	// Fall back to an empty string for JSON that fails to parse back, while JSON from the encoder always parses back
	if err != nil {
		return hujson.Value{Value: hujson.String("")}
	}
	return v
}

// name reads a member's name.
func name(m hujson.ObjectMember) string {
	l, ok := m.Name.Value.(hujson.Literal)
	// Take a name that lacks a string as empty
	if !ok {
		return ""
	}
	return l.String()
}

// samePackage reports whether a feature key names a package, under any tag or digest.
func samePackage(key, pkg string) bool {
	rest, ok := strings.CutPrefix(key, pkg)
	return ok && (rest == "" || rest[0] == ':' || rest[0] == '@')
}
