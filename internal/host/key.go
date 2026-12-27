package host

import (
	"errors"
	"fmt"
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

// ErrNoMarkerKey reports a key file that holds something other than a key, which the host keeps as it is, as a new key
// would hand every secret a new marker.
var ErrNoMarkerKey = errors.New("holds no marker key")

// MarkerKey hands back the home's key the file at the path holds, drawing one and keeping it there, open to its owner
// alone, where the file is yet to exist. Of several starts at once one draws the key and every start reads it back. The
// key stays on the host, and the cage holds the markers it derives alone.
func MarkerKey(path string) (string, error) {
	key, err := readMarkerKey(path)
	// Hand back the key the file holds, or a file that fails to read
	if !errors.Is(err, fs.ErrNotExist) {
		return key, err
	}
	drawn, err := standin.NewKey()
	// Hand back randomness that fails to draw
	if err != nil {
		return "", err
	}
	// Hand back a state folder that fails to appear
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	// Hand back a key file that fails to appear for a reason other than another start's key
	if err := atomicfile.Create(path, []byte(drawn+"\n"), 0o600); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	return readMarkerKey(path)
}

// readMarkerKey reads the home's key the file at the path holds, and turns away a file that holds no key.
func readMarkerKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	// Hand back a file that fails to read
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(string(data))
	// Turn away a file that holds no key
	if !standin.IsKey(key) {
		return "", fmt.Errorf("%s %w, want 64 lower-case hex digits", path, ErrNoMarkerKey)
	}
	return key, nil
}
