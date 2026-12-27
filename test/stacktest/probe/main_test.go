package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// aServer serves the suite's test handlers on the loopback for the test, and hands back its base URL and the CA's file.
func aServer(t *testing.T) (string, string) {
	t.Helper()
	caPEM, port := stacktest.ATestServer(t, "127.0.0.1", 0, "localhost")
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	// Stop when the CA's file stays unwritten
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return "https://localhost:" + strconv.Itoa(port), caFile
}

// Every mode reaches the test server and reads its answer, the token mode sending the marker of the secret it names.
func TestEveryModeReachesTheTestServer(t *testing.T) {
	base, caFile := aServer(t)
	filled := filepath.Join(t.TempDir(), secrets.FilledFile)
	// Stop when the list of filled secrets stays unwritten
	if err := os.WriteFile(filled, []byte(fixture.Secret+"="+fixture.SecretMarker+"\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("O3S_FILLED_FILE", filled)
	sum := sha256.Sum256([]byte(fixture.SecretMarker))
	tests := map[string]struct{ path, want string }{
		"grpc":  {"/echo.Echo/Say", message},
		"exec":  {"/exec", message},
		"token": {"/token", hex.EncodeToString(sum[:])},
	}
	// Run every mode
	for mode, tt := range tests {
		var out bytes.Buffer

		err := run([]string{"-ca", caFile, "-secret", fixture.Secret, mode, base + tt.path}, &out)

		// Require the answer each mode expects
		if err != nil || strings.TrimSpace(out.String()) != tt.want {
			t.Errorf("probe %s = %q, %v, want %q", mode, out.String(), err, tt.want)
		}
	}
}

// A command line without a mode is turned away.
func TestRunTurnsAwayACommandLineWithoutAMode(t *testing.T) {
	// Require the usage
	if err := run([]string{"-ca", "x"}, &bytes.Buffer{}); err != errUsage { //nolint:errorlint // run hands back the error itself
		t.Errorf("run = %v, want errUsage", err)
	}
}
