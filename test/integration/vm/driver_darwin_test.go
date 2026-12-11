//go:build integration

package vm_test

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// entitlements is the file of entitlements a release signs o3s with, the virtualization entitlement among them.
var entitlements = filepath.Join("..", "..", "..", "vz.entitlements")

// aDriver hands back the driver that runs a home's VM on macOS, in this o3s signed with the entitlements of a release.
func aDriver(t *testing.T) vm.Driver {
	t.Helper()
	o3s := anO3s(t)
	// Stop when o3s fails to sign
	if out, err := exec.CommandContext(t.Context(), "codesign", "--force", "--entitlements", entitlements, "--sign", "-", o3s).CombinedOutput(); err != nil {
		t.Fatalf("Setup: codesign = %v\n%s", err, out)
	}
	return vm.VZ{O3s: o3s}
}
