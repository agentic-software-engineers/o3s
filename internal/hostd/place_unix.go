//go:build unix

package hostd

import (
	"fmt"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// PlaceInVM settles where the host process of a home in its VM keeps its files, the cage's connections arriving over
// the VM's vsock, and makes the folders open to their owner alone.
func PlaceInVM(name string, v relay.VsockHost) (Place, error) {
	p := Place{Name: name, Home: paths.HomeFiles(name), State: paths.Home(name), Sockets: paths.Sockets(name), Transport: v}
	// Turn away socket paths the kernel would cut short, the vsock ports' paths sharing one length
	for _, path := range []string{filepath.Join(p.Sockets, longestSocket), v.Path(relay.DNS)} {
		// Name the first path past the limit
		if len(path) > maxSocketPath {
			return Place{}, fmt.Errorf("%w: %s", ErrPathTooLong, path)
		}
	}
	// Make each folder, open to its owner alone
	for _, dir := range []string{p.State, p.Sockets, p.Home} {
		// Hand back a folder that fails to close to its owner
		if err := paths.Private(dir); err != nil {
			return Place{}, err
		}
	}
	return p, nil
}
