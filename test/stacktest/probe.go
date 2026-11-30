package stacktest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// Where the probe and the CA it trusts sit inside the cage.
const (
	// ProbePath is the probe inside the cage.
	ProbePath = "/tmp/o3s-probe"
	// ProbeCA is the test servers' CA inside the cage, which the probe trusts beside the system's.
	ProbeCA = "/tmp/o3s-probe-ca.pem"
)

// AProbeIn builds the probe for the cage and copies it into the running service, with the test servers' CA beside
// it.
func AProbeIn(tb testing.TB, service string, caPEM []byte) {
	tb.Helper()
	dir := tb.TempDir()
	bin := filepath.Join(dir, "probe")
	build := exec.CommandContext(tb.Context(), "go", "build", "-buildvcs=false", "-trimpath", "-o", bin, "./test/stacktest/probe")
	build.Dir = Repo(tb)
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
	// Stop when the probe fails to build
	if out, err := build.CombinedOutput(); err != nil {
		tb.Fatalf("Setup: build the probe: %v\n%s", err, out)
	}
	ca := filepath.Join(dir, "ca.pem")
	// Stop when the CA's file stays unwritten
	if err := os.WriteFile(ca, caPEM, 0o600); err != nil {
		tb.Fatalf("Setup: write the CA: %v", err)
	}
	// Copy the probe and the CA into the service
	for src, dst := range map[string]string{bin: ProbePath, ca: ProbeCA} {
		// Stop when a file fails to reach the service
		if out, err := Compose(tb, "cp", src, service+":"+dst); err != nil {
			tb.Fatalf("Setup: copy %s into %s: %v\n%s", filepath.Base(src), service, err, out)
		}
	}
}
