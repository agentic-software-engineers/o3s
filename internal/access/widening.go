package access

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// errNoMetadata marks a cage that carries no list of what it was built with.
var errNoMetadata = errors.New("the cage's metadata lists nothing it was built with")

// The names of what widens a cage beside its features: the home's own devcontainer.json, and the image the features
// are installed on.
const (
	Home  = "devcontainer.json"
	Image = "image"
)

// Widenings reads what each feature a cage was built with widens, in the order they were installed, from the metadata
// the devcontainer CLI labels the cage with: one entry per feature with the fields of its devcontainer-feature.json,
// after the image's entries and before the home's own devcontainer.json, which carry no id. An entry that widens
// nothing stays out. The CLI writes the entries in this order and leaves out an empty one (devcontainers/cli v0.90.0,
// src/spec-node/imageMetadata.ts, lines 301-305), so an image's last entry passes for the home's where the home's own
// devcontainer.json sets nothing the label holds and no feature follows the image. Every devcontainer.json o3s writes
// sets remoteUser, which the label holds.
func Widenings(metadata string) ([]Widening, error) {
	var entries []struct {
		ID          string   `json:"id"`
		Privileged  bool     `json:"privileged"`
		CapAdd      []string `json:"capAdd"`
		SecurityOpt []string `json:"securityOpt"`
		Mounts      []mount  `json:"mounts"`
	}
	// Hand back metadata in another shape
	if err := json.Unmarshal([]byte(metadata), &entries); err != nil {
		return nil, fmt.Errorf("read the cage's metadata: %w", err)
	}
	// Hand back metadata without a list
	if entries == nil {
		return nil, errNoMetadata
	}
	out := []Widening{}
	// Take every entry that widens the cage
	for i, e := range entries {
		// Leave out an entry that widens nothing
		if !e.Privileged && len(e.CapAdd)+len(e.SecurityOpt)+len(e.Mounts) == 0 {
			continue
		}
		name := e.ID
		// Name an entry without an id, the home's own where it is the last
		switch {
		case name == "" && i == len(entries)-1:
			name = Home
		case name == "":
			name = Image
		}
		w := Widening{Feature: name, Privileged: e.Privileged, CapAdd: e.CapAdd, SecurityOpt: e.SecurityOpt}
		// Take each mount in its one form
		for _, m := range e.Mounts {
			w.Mounts = append(w.Mounts, string(m))
		}
		out = append(out, w)
	}
	return out, nil
}

// mount is a mount as docker's --mount takes it, which the metadata writes so or as an object.
type mount string

// UnmarshalJSON reads a mount from either form.
func (m *mount) UnmarshalJSON(data []byte) error {
	// Take a mount in docker's own form as it is
	if strings.HasPrefix(string(data), `"`) {
		return json.Unmarshal(data, (*string)(m))
	}
	var o struct {
		Type   string `json:"type"`
		Source string `json:"source"`
		Target string `json:"target"`
	}
	// Hand back a mount in a form of its own
	if err := json.Unmarshal(data, &o); err != nil {
		return err
	}
	var fields []string
	// Write each field the object holds
	for _, f := range [][2]string{{"type", o.Type}, {"source", o.Source}, {"target", o.Target}} {
		// Leave out a field the object lacks
		if f[1] != "" {
			fields = append(fields, f[0]+"="+f[1])
		}
	}
	*m = mount(strings.Join(fields, ","))
	return nil
}
