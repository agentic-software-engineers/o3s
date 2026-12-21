//go:build linux || darwin || windows || js

package vm

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/sshconfig"
)

// guestUser is the user the base image gives SSH to.
const guestUser = "ubuntu"

// GuestSSHPort is the vsock port on which a VM's SSH answers.
const GuestSSHPort uint32 = 22

// The SSH folder in a VM's folder, and the files it holds.
const (
	sshFolder      = "ssh"
	userKeyFile    = "key"
	knownHostsFile = "known_hosts"
	sshConfigFile  = "config"
)

// sshKeys are the keys a VM is made with, new for each VM: the key its user accepts, and its own host key.
type sshKeys struct {
	// userPrivate is the user's private key, which the host keeps.
	userPrivate []byte
	// userPublic is the user's public key, which the guest accepts.
	userPublic string
	// hostPrivate is the guest's host key, which the guest alone keeps.
	hostPrivate string
	// hostPublic is the guest's public host key, which the host pins.
	hostPublic string
}

// newSSHKeys makes a new key for a VM's user and a new host key for the VM.
func newSSHKeys() (sshKeys, error) {
	userPrivate, userPublic, err := newKey()
	// Hand back a user's key that fails to appear
	if err != nil {
		return sshKeys{}, err
	}
	hostPrivate, hostPublic, err := newKey()
	return sshKeys{userPrivate: userPrivate, userPublic: userPublic, hostPrivate: string(hostPrivate), hostPublic: hostPublic}, err
}

// newKey makes an ed25519 key pair, the private half in OpenSSH's file form and the public half as one line.
func newKey() ([]byte, string, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	// Hand back a key that fails to appear
	if err != nil {
		return nil, "", err
	}
	block, err := ssh.MarshalPrivateKey(private, "")
	// Hand back a key that fails to write down
	if err != nil {
		return nil, "", err
	}
	sshPublic, err := ssh.NewPublicKey(public)
	// Hand back a public key that fails to write down
	if err != nil {
		return nil, "", err
	}
	return pem.EncodeToMemory(block), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPublic))), nil
}

// writeSSHKeys keeps the user's key in the VM's SSH folder, readable by its owner alone, and pins the guest's host key
// under the VM's name.
func writeSSHKeys(dir, name string, k sshKeys) error {
	folder := filepath.Join(dir, sshFolder)
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	// Hand back a key that fails to keep
	if err := atomicfile.Write(filepath.Join(folder, userKeyFile), k.userPrivate, 0o600); err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(folder, knownHostsFile), []byte(name+" "+k.hostPublic+"\n"), 0o600)
}

// writeSSHConfig writes the VM's SSH entry, which reaches the guest's user through the given o3s with the VM's own
// key, and takes the guest's pinned host key alone.
func writeSSHConfig(dir, name, proxy string) error {
	return sshconfig.WriteHost(filepath.Join(dir, sshFolder, sshConfigFile), sshHost(dir, name, proxy))
}

// SSHHost is the SSH entry of a VM, which reaches the guest's user through the given o3s with the VM's own key, and
// takes the guest's pinned host key alone.
func SSHHost(name, proxy string) sshconfig.Host {
	return sshHost(vmDir(name), name, proxy)
}

// sshHost is the SSH entry of the VM whose folder is dir.
func sshHost(dir, name, proxy string) sshconfig.Host {
	folder := filepath.Join(dir, sshFolder)
	return sshconfig.Host{
		Alias:      name,
		KeyAlias:   name,
		User:       guestUser,
		Key:        filepath.Join(folder, userKeyFile),
		KnownHosts: filepath.Join(folder, knownHostsFile),
		Proxy:      []string{proxy, "ssh-proxy", name},
	}
}

// sshArgs is the SSH command line that runs a command in the VM through its own entry, with a terminal where the
// caller has one, each word quoted so the guest's shell keeps it whole.
func sshArgs(dir, name string, tty bool, args []string) []string {
	terminal := "-T"
	// Ask for a terminal where the caller has one
	if tty {
		terminal = "-t"
	}
	out := []string{"-F", filepath.Join(dir, sshFolder, sshConfigFile), terminal, name, "--"}
	// Quote every word for the guest's shell
	for _, a := range args {
		out = append(out, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
	}
	return out
}
