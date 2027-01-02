package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
)

// The cage's login key is made once, readable by its owner alone, and a later call hands back the same public half.
func TestLoginKeyIsMadeOnceAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cage-ssh", cageKeyFile)

	first, err := loginKey(path)
	// Stop when the key fails to appear
	if err != nil {
		t.Fatalf("loginKey() = %v", err)
	}
	again, err := loginKey(path)

	// Require the same public half from the kept key
	if err != nil || again != first {
		t.Errorf("loginKey() again = %q, %v, want %q", again, err, first)
	}
	info, err := os.Stat(path)
	// Require the key readable by its owner alone
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the key's mode = %v, %v, want 0600", info, err)
	}
}

// The steps for the machine a session over SSH comes from carry the host's o3s as the shells and ssh read it back: as
// it is where nothing needs quotes, with every % doubled in the entry's proxy alone, and quoted for a POSIX shell with
// one sentence saying so where a word needs quotes.
func TestCageSSHStepsQuoteTheHostsO3sAsItIsRead(t *testing.T) {
	tests := []struct {
		name, self, proxy, authorize string
		posix                        bool
	}{
		{"a plain path", "/home/ubuntu/.local/bin/o3s",
			"  ProxyCommand ssh -a -T -o ClearAllForwardings=yes " + fixture.SSHHost + " /home/ubuntu/.local/bin/o3s --home o3s cage ssh-proxy\n",
			"\nssh " + fixture.SSHHost + " /home/ubuntu/.local/bin/o3s --home o3s cage ssh-authorize < ", false},
		{"a path with a percent sign", "/opt/o3s%h/o3s",
			"  ProxyCommand ssh -a -T -o ClearAllForwardings=yes " + fixture.SSHHost + " /opt/o3s%%h/o3s --home o3s cage ssh-proxy\n",
			"\nssh " + fixture.SSHHost + " /opt/o3s%h/o3s --home o3s cage ssh-authorize < ", false},
		{"a path with a space", "/opt/my o3s/o3s",
			"  ProxyCommand ssh -a -T -o ClearAllForwardings=yes " + fixture.SSHHost + ` ''\''/opt/my o3s/o3s'\'' --home o3s cage ssh-proxy'` + "\n",
			"\nssh " + fixture.SSHHost + ` ''\''/opt/my o3s/o3s'\'' --home o3s cage ssh-authorize' < `, true},
	}
	// Check every path
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cageSSHSteps(fixture.SSHHost, tt.self, homes.Record{Name: homes.Default}, "o3s.code-workspace")

			// Report a proxy, a run or a sentence on quoting that differs
			if !strings.Contains(got, tt.proxy) || !strings.Contains(got, tt.authorize) || strings.Contains(got, "POSIX shell") != tt.posix {
				t.Errorf("cageSSHSteps() = %s, want the proxy %q, the run %q, and the POSIX sentence %t", got, tt.proxy, tt.authorize, tt.posix)
			}
		})
	}
}
