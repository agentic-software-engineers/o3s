//go:build linux || darwin

package sshagent_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sshagent"
)

// The host key files list a destination they name, and leave out one they lack.
func TestListedNamesTheHostsTheFilesList(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(priv)
	files := []string{knownHosts(t, fixture.SSHHost, sshServer{hostKey: host}), "/nonexistent"}

	listed := sshagent.Listed(files, fixture.SSHHost)
	other := sshagent.Listed(files, fixture.OtherSSHHost)

	// Require the listed host alone
	if !listed || other {
		t.Errorf("Listed(%s) = %v, Listed(%s) = %v, want true and false", fixture.SSHHost, listed, fixture.OtherSSHHost, other)
	}
}
