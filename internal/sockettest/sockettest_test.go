package sockettest_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// maxSocketPath is the longest socket path every Unix the host may run takes, less the closing zero.
const maxSocketPath = 103

// A test of any name gets a folder that holds a VM's vsock port, the longest socket path o3s places below its data
// folder, within the limit, and the folder goes once the test ends.
func TestDirFitsASocketWhateverTheTestsName(t *testing.T) {
	var dir string

	t.Run(strings.Repeat("a test with a long name ", 8), func(t *testing.T) {
		dir = sockettest.Dir(t)
		socket := filepath.Join(dir, "o3s", "vm", fixture.VMName, filepath.Base(fixture.VsockSocket))

		path := fmt.Sprintf("%s_%d", socket, relay.ReadyPort)

		// Require a socket path within the limit
		if len(path) > maxSocketPath {
			t.Errorf("socket path %s has %d bytes, want at most %d", path, len(path), maxSocketPath)
		}
	})

	_, err := os.Stat(dir)
	// Require the folder gone once its test ends
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder %s after its test = %v, want it gone", dir, err)
	}
}
