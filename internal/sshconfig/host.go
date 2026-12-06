package sshconfig

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// Host is the SSH entry of one VM, which an SSH client reaches through a proxy command at every connection.
type Host struct {
	// Alias is the name a client reaches the VM by.
	Alias string
	// KeyAlias is the name the VM's host key is pinned under.
	KeyAlias string
	// User is the VM's user.
	User string
	// Key is the private key the VM's user accepts.
	Key string
	// KnownHosts is the file that pins the VM's host key.
	KnownHosts string
	// Proxy is the command that carries a connection to the VM, the program first.
	Proxy []string
	// Fdpass marks a proxy that hands SSH the connection it opens and leaves.
	Fdpass bool
}

// WriteHost writes the VM's entry to path, readable by its owner alone, with paths in the form every SSH client reads.
func WriteHost(path string, h Host) error {
	proxy := append([]string{quote(h.Proxy[0])}, h.Proxy[1:]...)
	lines := []string{
		"Host " + h.Alias,
		"  User " + h.User,
		"  IdentityFile " + quote(h.Key),
		"  IdentitiesOnly yes",
		"  StrictHostKeyChecking yes",
		"  UserKnownHostsFile " + quote(h.KnownHosts),
		"  HostKeyAlias " + h.KeyAlias,
		"  ControlMaster no",
		"  ControlPath none",
		"  ProxyCommand " + strings.Join(proxy, " "),
	}
	// Let a proxy that hands over its connection leave once it has
	if h.Fdpass {
		lines = append(lines, "  ProxyUseFdpass yes")
	}
	// Hand back a folder for the entry that fails to appear
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

// RemoveHost removes the VM's entry, and passes where it is already gone.
func RemoveHost(path string) error {
	err := os.Remove(path)
	// Pass where the entry is already gone
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// quote writes a path with forward slashes inside quotes, which SSH clients read on every system.
func quote(path string) string {
	return `"` + filepath.ToSlash(path) + `"`
}
