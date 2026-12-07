package vm_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// The VM's logs are every log the manager writes in the VM's folder, its host agent's and its serial consoles', by
// their paths.
func TestLogsNamesEveryLogInTheVMsFolder(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dir := filepath.Join(paths.VMs(), fixture.VMName)
	// Stop when the VM's folder fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Write the logs and a file beside them
	for _, name := range []string{"ha.stderr.log", "serial.log", "disk"} {
		// Stop when a file stays unwritten
		if err := os.WriteFile(filepath.Join(dir, name), []byte(fixture.Message), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}

	logs, err := vm.Logs(fixture.VMName)

	want := []string{filepath.Join(dir, "ha.stderr.log"), filepath.Join(dir, "serial.log")}
	// Require the logs alone
	if diff := cmp.Diff(want, logs); err != nil || diff != "" {
		t.Errorf("Logs() = %v, (-want +got):\n%s", err, diff)
	}
}
