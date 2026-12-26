package home

import (
	"embed"
	"io/fs"

	"github.com/agentic-software-engineers/o3s/schema"
)

// source is where the binary keeps the stack it writes into every home's .devcontainer.
const source = "stack"

// files holds the stack and the templates o3s seeds a home's own files from.
//
//go:embed stack templates
var files embed.FS

// Schema is the JSON schema every home's settings file follows, the one o3s writes beside it.
func Schema() []byte {
	data, _ := fs.ReadFile(schema.FS, schema.Settings)
	return data
}
