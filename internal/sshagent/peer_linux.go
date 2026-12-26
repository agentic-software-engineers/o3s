package sshagent

import "golang.org/x/sys/unix"

// peerUID reads the user of the process at the other end of the socket, by the credentials the kernel keeps for the
// connection (SO_PEERCRED).
func peerUID(fd int) (uint32, error) {
	cred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	// Hand back credentials that fail to read
	if err != nil {
		return 0, err
	}
	return cred.Uid, nil
}
