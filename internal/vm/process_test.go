//go:build linux || darwin

package vm

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// aVM lays out the folder of a VM that exists, its disk in place, and hands back the folder.
func aVM(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dir := vmDir(fixture.VMName)
	// Stop when the VM's folder fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	_ = os.WriteFile(filepath.Join(dir, diskFile), nil, 0o600)
	return dir
}
