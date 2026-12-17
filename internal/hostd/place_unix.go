//go:build unix

package hostd

import "github.com/agentic-software-engineers/o3s/internal/relay"

// vsockPaths are the socket paths of the VM's vsock on the host, one per port and all of one length, so the first
// stands for every one.
func vsockPaths(v relay.VsockHost) []string {
	return []string{v.Path(relay.DNS)}
}
