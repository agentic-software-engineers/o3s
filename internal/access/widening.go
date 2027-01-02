package access

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Widening is what an installed feature widens in the cage beyond o3s's own stack, in the fields of the Dev Container
// Features specification.
type Widening struct {
	// Feature is the feature by the id the home installs it with.
	Feature string `json:"feature"`
	// Privileged marks a feature that runs the cage with full privileges.
	Privileged bool `json:"privileged,omitempty"`
	// CapAdd are the Linux capabilities the feature adds.
	CapAdd []string `json:"capAdd,omitempty"`
	// SecurityOpt are the security options the feature sets, such as a seccomp profile.
	SecurityOpt []string `json:"securityOpt,omitempty"`
	// Mounts are what the feature mounts into the cage, each as docker's --mount takes it.
	Mounts []string `json:"mounts,omitempty"`
}

// errNoMetadata marks a cage that carries no list of what it was built with.
var errNoMetadata = errors.New("the cage's metadata lists nothing it was built with")

// Widenings reads what each feature a cage was built with widens, in the order they were installed, from the metadata
// the devcontainer CLI labels the cage with: one entry per feature with the fields of its devcontainer-feature.json.
// A feature that widens nothing stays out, and so does an entry without an id, which is an image's or the home's own.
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
	// Take every feature that widens the cage
	for _, e := range entries {
		// Leave out an entry of no feature, and a feature that widens nothing
		if e.ID == "" || !e.Privileged && len(e.CapAdd)+len(e.SecurityOpt)+len(e.Mounts) == 0 {
			continue
		}
		w := Widening{Feature: e.ID, Privileged: e.Privileged, CapAdd: e.CapAdd, SecurityOpt: e.SecurityOpt}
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
