package sshagent

import "golang.org/x/sys/unix"

// peerUID reads the user of the process at the other end of the socket, by the credentials the kernel keeps for the
// connection (LOCAL_PEERCRED, which getpeereid reads).
func peerUID(fd int) (uint32, error) {
	cred, err := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	// Hand back credentials that fail to read
	if err != nil {
		return 0, err
	}
	return cred.Uid, nil
}
