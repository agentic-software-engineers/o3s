package sshconfig_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sshconfig"
)

// aHost is the entry the tests write for a VM.
var aHost = sshconfig.Host{
	Alias:      "o3s",
	KeyAlias:   "lima-o3s",
	User:       fixture.GuestUser,
	Key:        filepath.Join("/data", "vm", "_config", "user"),
	KnownHosts: filepath.Join("/data", "vm", "o3s", "ssh.known_hosts"),
	Proxy:      []string{filepath.Join("/opt", "o3s app", "o3s"), "ssh-proxy", "o3s"},
}

// A VM's host file names the VM by its alias, pins its key, and reaches it through the proxy command at every connection.
func TestWriteHostPinsTheKeyAndReachesTheVMThroughTheProxy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh", "o3s.config")

	err := sshconfig.WriteHost(path, aHost)

	// Stop when the file stays unwritten
	if err != nil {
		t.Fatalf("WriteHost() = %v", err)
	}
	data, _ := os.ReadFile(path)
	want := `Host o3s
  User ` + fixture.GuestUser + `
  IdentityFile "/data/vm/_config/user"
  IdentitiesOnly yes
  StrictHostKeyChecking yes
  UserKnownHostsFile "/data/vm/o3s/ssh.known_hosts"
  HostKeyAlias lima-o3s
  ControlMaster no
  ControlPath none
  ProxyCommand "/opt/o3s app/o3s" ssh-proxy o3s
`
	// Require the whole entry
	if diff := cmp.Diff(want, string(data)); diff != "" {
		t.Errorf("host file (-want +got):\n%s", diff)
	}
}

// A VM whose proxy hands SSH the connection itself has its entry say so, so the proxy leaves once it has.
func TestWriteHostLetsTheProxyHandOverTheConnection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh", "o3s.config")
	h := aHost
	h.Fdpass = true

	err := sshconfig.WriteHost(path, h)

	data, _ := os.ReadFile(path)
	// Require the hand-over right after the proxy command
	if err != nil || !strings.HasSuffix(string(data), "ssh-proxy o3s\n  ProxyUseFdpass yes\n") {
		t.Errorf("WriteHost() = %v, host file:\n%s\nwant ProxyUseFdpass after the proxy command", err, data)
	}
}

// A VM's host file is readable by its owner alone.
func TestWriteHostKeepsTheFileToItsOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh", "o3s.config")

	err := sshconfig.WriteHost(path, aHost)

	info, statErr := os.Stat(path)
	// Require a file only its owner reads and writes
	if err != nil || statErr != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("WriteHost() = %v, stat = %v, %v, want a file with mode 0600", err, info, statErr)
	}
}

// Removing a VM's host file takes it away, and passes again once it is gone.
func TestRemoveHostTakesTheFileAway(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh", "o3s.config")
	// Stop when the file stays unwritten
	if err := sshconfig.WriteHost(path, aHost); err != nil {
		t.Fatalf("Setup: WriteHost() = %v", err)
	}

	first, second := sshconfig.RemoveHost(path), sshconfig.RemoveHost(path)

	_, err := os.Stat(path)
	// Require the file gone and both removals passed
	if first != nil || second != nil || !os.IsNotExist(err) {
		t.Errorf("RemoveHost() twice = %v, %v, stat = %v, want both to pass and the file gone", first, second, err)
	}
}
