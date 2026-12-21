//go:build !js

package secrets

import (
	"os"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// read hands back the secrets file the machine keeps.
func read(path string) ([]byte, error) {
	return os.ReadFile(path)
}

// write keeps the secrets file in a folder for its owner alone, and replaces it in a single step.
func write(path string, data []byte) error {
	// Hand back a folder that stays uncreated
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o600)
}
