package sshagent

import (
	"errors"
	"net"
	"os"
	"path/filepath"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/agentic-software-engineers/o3s/internal/config"
)

// KnownHostsFiles are the files OpenSSH's client reads host keys from by default, the user's own and the system's.
func KnownHostsFiles() []string {
	files := []string{"/etc/ssh/ssh_known_hosts", "/etc/ssh/ssh_known_hosts2"}
	home, err := os.UserHomeDir()
	// Read the user's own files first, where the user has a home folder
	if err == nil {
		files = append([]string{filepath.Join(home, ".ssh", "known_hosts"), filepath.Join(home, ".ssh", "known_hosts2")}, files...)
	}
	return files
}

// anyAddress stands for the address a session reached, which the host keys are looked up apart from.
var anyAddress = &net.TCPAddr{IP: net.IPv4zero, Port: 22}

// hostKeys reads the host keys of the files that exist, and none where every file is missing.
func hostKeys(files []string) (ssh.HostKeyCallback, error) {
	var present []string
	// Keep the files that exist
	for _, f := range files {
		// Keep a file that exists
		if _, err := os.Stat(f); err == nil {
			present = append(present, f)
		}
	}
	return knownhosts.New(present...)
}

// address is the form the host key files look a destination up by, its host with SSH's own port where it names none,
// and without the user it names.
func address(destination string) string {
	_, destination = config.SplitDestination(destination)
	// Keep a destination that names its port
	if _, _, err := net.SplitHostPort(destination); err == nil {
		return destination
	}
	return net.JoinHostPort(destination, "22")
}

// matches reports whether the files list the host key for the destination.
func matches(files []string, destination string, key ssh.PublicKey) bool {
	check, err := hostKeys(files)
	// Match nothing while the files fail to read
	if err != nil {
		return false
	}
	return check(address(destination), anyAddress, key) == nil
}

// Listed reports whether the files list any host key for the destination.
func Listed(files []string, destination string) bool {
	check, err := hostKeys(files)
	// List nothing while the files fail to read
	if err != nil {
		return false
	}
	var keyErr *knownhosts.KeyError
	err = check(address(destination), anyAddress, probe{})
	return err == nil || errors.As(err, &keyErr) && len(keyErr.Want) > 0
}

// probe is a host key no file lists, which a lookup tells the listed keys of a destination by.
type probe struct{}

// Type names the probe's kind, one no file lists.
func (probe) Type() string { return "o3s-probe" }

// Marshal is the probe's empty blob.
func (probe) Marshal() []byte { return []byte{0, 0, 0, 9, 'o', '3', 's', '-', 'p', 'r', 'o', 'b', 'e'} }

// Verify turns every signature away.
func (probe) Verify([]byte, *ssh.Signature) error { return errors.New("probe") }
