//go:build !unix

package sshagent

// owned turns away every socket, since the user's agents are Unix sockets on the systems o3s relays them on.
func owned(string) error {
	return ErrNotOwned
}
