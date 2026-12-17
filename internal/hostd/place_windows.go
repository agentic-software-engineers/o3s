package hostd

import "github.com/agentic-software-engineers/o3s/internal/relay"

// vsockPaths are the socket paths of the VM's vsock on the host, none for Hyper-V sockets, which a GUID addresses.
func vsockPaths(relay.VsockHost) []string {
	return nil
}
