//go:build unix || js

package hostd

import "github.com/agentic-software-engineers/o3s/internal/relay"

// transport carries the cage's connections over Unix sockets in the folder.
func transport(dir string) (relay.Transport, error) {
	return relay.Unix{Dir: dir}, nil
}
