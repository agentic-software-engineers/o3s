package sshagent

import (
	"net"
	"os"

	"golang.org/x/sys/unix"
)

// peerOwned checks that the process at the other end of the socket runs as the user the process runs as, by the
// credentials the kernel keeps for the connection (SO_PEERCRED).
func peerOwned(c net.Conn) error {
	uid, err := peerUID(c, func(fd int) (uint32, error) {
		cred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
		// Hand back credentials that fail to read
		if err != nil {
			return 0, err
		}
		return cred.Uid, nil
	})
	// Turn away a peer of another user, or one whose user stays unknown
	if err != nil || int(uid) != os.Getuid() {
		return ErrNotOwned
	}
	return nil
}
