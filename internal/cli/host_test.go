package cli

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// The home's service carries the variables that place the home's files and the CAs the host process trusts, each that
// holds a value, in the order of their names.
func TestTheHostServiceCarriesTheVariablesTheProcessReads(t *testing.T) {
	t.Setenv("O3S_SECRETS_DIR", "")
	t.Setenv("SSL_CERT_DIR", "")
	t.Setenv("SSL_CERT_FILE", "/etc/ssl/certs/ca-certificates.crt")
	t.Setenv("XDG_CONFIG_HOME", "/home/ubuntu/.config")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	t.Setenv("XDG_STATE_HOME", fixture.StateDir)

	got := hostEnv()

	want := []string{
		"SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt",
		"XDG_CONFIG_HOME=/home/ubuntu/.config",
		"XDG_RUNTIME_DIR=/run/user/1000",
		"XDG_STATE_HOME=" + fixture.StateDir,
	}
	// Report variables other than the ones that hold a value
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("hostEnv() (-want +got):\n%s", diff)
	}
}
