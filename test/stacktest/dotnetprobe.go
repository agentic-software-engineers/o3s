package stacktest

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// DotnetProbePath is the .NET probe inside the cage.
const DotnetProbePath = "/tmp/o3s-dotnet-probe"

// dotnetRuntimes names the .NET runtime each architecture the cage runs on publishes for.
var dotnetRuntimes = map[string]string{"amd64": "linux-x64", "arm64": "linux-arm64"}

// ADotnetProbeIn publishes the .NET probe for the cage, a client with .NET's default certificate checks, with its
// build files in the test's own folder, and copies it into the running service.
func ADotnetProbeIn(tb testing.TB, service string) {
	tb.Helper()
	dir := tb.TempDir()
	cmd := exec.CommandContext(tb.Context(), "dotnet", "publish", filepath.Join("test", "stacktest", "dotnetprobe"),
		"--configuration", "Release", "--runtime", dotnetRuntimes[runtime.GOARCH], "--output", dir,
		"--artifacts-path", filepath.Join(dir, "artifacts"))
	cmd.Dir = Repo(tb)
	cmd.Env = append(slices.Clone(userEnv), "DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_NOLOGO=1")
	// Stop when the probe fails to publish
	if out, err := cmd.CombinedOutput(); err != nil {
		tb.Fatalf("Setup: publish the .NET probe: %v\n%s", err, out)
	}
	// Stop when the probe fails to reach the service
	if out, err := Compose(tb, "cp", filepath.Join(dir, "o3s-dotnet-probe"), service+":"+DotnetProbePath); err != nil {
		tb.Fatalf("Setup: copy the .NET probe into %s: %v\n%s", service, err, out)
	}
}
