package sshconfig_test

import (
	"bytes"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/agentic-software-engineers/o3s/internal/sshconfig"
)

// A new key's public half is the one line an authorized_keys file takes, and the private half holds that same key.
func TestNewKeyPairsItsHalves(t *testing.T) {
	private, public, err := sshconfig.NewKey()

	// Stop when the key fails to appear
	if err != nil {
		t.Fatalf("NewKey() = %v", err)
	}
	signer, err := ssh.ParsePrivateKey(private)
	// Stop when the private half fails to read
	if err != nil {
		t.Fatalf("ParsePrivateKey() = %v", err)
	}
	parsed, _, _, _, err := ssh.ParseAuthorizedKey([]byte(public))
	// Require the public half to be the private half's own key
	if err != nil || !bytes.Equal(parsed.Marshal(), signer.PublicKey().Marshal()) {
		t.Errorf("NewKey() public half = %q, %v, want the private half's key", public, err)
	}
}
