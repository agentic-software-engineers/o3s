package sshconfig

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"strings"

	"golang.org/x/crypto/ssh"
)

// NewKey makes an ed25519 key pair, the private half in OpenSSH's file form and the public half as one line.
func NewKey() ([]byte, string, error) {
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
