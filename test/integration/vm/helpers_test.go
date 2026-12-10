//go:build integration && (linux || darwin || windows)

package vm_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// anO3s builds this o3s for the VM's SSH entry to run as its proxy, and hands back its path.
func anO3s(t *testing.T) string {
	t.Helper()
	name := "o3s"
	// Give the program the extension Windows starts programs by
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(t.TempDir(), name)
	// Stop when o3s fails to build
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", path, "github.com/agentic-software-engineers/o3s/cmd/o3s").CombinedOutput(); err != nil {
		t.Fatalf("Setup: go build = %v\n%s", err, out)
	}
	return path
}

// keepingTheVMsLogs copies the VM's logs, its console's among them, into a folder by the test's name in the folder the
// run names, where the test fails, ahead of the VM's removal.
func keepingTheVMsLogs(t *testing.T, name string) {
	t.Helper()
	t.Cleanup(func() {
		logs := os.Getenv(stacktest.FailureLogsSetting)
		// Leave a passing test or a run that names no folder as it is
		if !t.Failed() || logs == "" {
			return
		}
		folder := filepath.Join(logs, strings.ReplaceAll(t.Name(), "/", "-"))
		files, _ := vm.Logs(name)
		// Note a folder for the logs that fails to appear
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Logf("keep the VM's logs: %v", err)
			return
		}
		// Copy each log, noting one that fails to copy
		for _, file := range files {
			data, err := os.ReadFile(file)
			// Note a log that fails to read
			if err != nil {
				t.Logf("keep the VM's log %s: %v", file, err)
				continue
			}
			_ = os.WriteFile(filepath.Join(folder, filepath.Base(file)), data, 0o600)
		}
	})
}

// started starts the VM, which returns once the guest says it is up, and hands back how long that took.
func started(t *testing.T, d vm.Driver, name string) time.Duration {
	t.Helper()
	start := time.Now()
	// Stop when the VM fails to come up
	if err := d.Start(t.Context(), name); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	return time.Since(start)
}

// guest runs a command in the VM and hands back what it printed.
func guest(t *testing.T, d vm.Driver, name string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := d.Exec(t.Context(), name, nil, &out, &out, args...)
	return out.String(), err
}

// withData sets the size of a stopped VM's data disk in its machine, as a change of the machine's settings does.
func withData(t *testing.T, m vm.Machine, size int64) {
	t.Helper()
	m.Data = size
	spec, _ := json.Marshal(m)
	// Stop when the machine fails to keep
	if err := os.WriteFile(filepath.Join(paths.VMs(), m.Name, "machine.json"), spec, 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}
