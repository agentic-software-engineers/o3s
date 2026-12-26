package host

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// MarkerKeyFile is the name of the file in a home's state on the host that holds the key each secret's marker derives
// from.
const MarkerKeyFile = "marker.key"

// MarkerKey hands back the home's key the file at the path holds, drawing one and keeping it there, open to its owner
// alone, where the file is yet to exist. The key stays on the host, and the cage holds the markers it derives alone.
func MarkerKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	// Keep the key the file holds
	if err == nil && strings.TrimSpace(string(data)) != "" {
		return strings.TrimSpace(string(data)), nil
	}
	// Hand back a file that exists and fails to read
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	key, err := standin.NewKey()
	// Hand back randomness that fails to draw
	if err != nil {
		return "", err
	}
	// Hand back a state folder that fails to appear
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	return key, atomicfile.Write(path, []byte(key+"\n"), 0o600)
}
