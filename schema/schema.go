// Package schema publishes the JSON schemas o3s reads: the settings of a home and the o3s metadata of a dev container
// feature. Both sit side by side at the root of FS, so the feature schema refers to the settings schema as a sibling
// and a feature's repository validates its metadata against the exact rules o3s loads, with package validate.
package schema

import "embed"

const (
	// Feature is the schema a feature's o3s metadata follows, written at customizations.o3s of its
	// devcontainer-feature.json.
	Feature = "feature.schema.json"
	// Settings is the schema a home's o3s.json follows, the one o3s writes beside it into .devcontainer.
	Settings = "o3s.schema.json"
)

// FS holds every schema at its root, each named by its file.
//
//go:embed *.schema.json
var FS embed.FS
