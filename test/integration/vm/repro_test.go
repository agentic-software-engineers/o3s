//go:build integration && darwin

package vm_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// startWait bounds each start of the repro loop well inside the driver's own ready wait.
const startWait = 8 * time.Minute

// A VM stops, keeps its size and starts again until a start hangs or the time runs out, printing the VM's trail and console
// at a hang.
func TestAVMRestartsUntilAStartHangs(t *testing.T) {
	// Skip a run that leaves the base image unnamed
	if os.Getenv("O3S_VM_IMAGE") == "" {
		t.Skip("set O3S_VM_IMAGE to a packed base image to run the VM")
	}
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	name := fixture.VMName
	d := aVM(t, aDriver(t), name)
	m := vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}
	// Stop when the VM fails to be created
	if err := d.Create(t.Context(), m); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	end, _ := t.Deadline()
	// Start, stop and resize while a full start still fits before the deadline
	for i := 1; time.Until(end) > startWait+5*time.Minute; i++ {
		began := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), startWait)
		err := d.Start(ctx, name)
		cancel()
		t.Logf("start %d: %v after %s", i, err, time.Since(began).Round(time.Second))
		// Print the trail and the consoles at a hang, then stop
		if err != nil {
			dir := filepath.Join(paths.VMs(), name)
			for _, f := range []string{"vz.trail.log", "serial.log", "serial.last.log", "vz.stderr.log"} {
				b, _ := os.ReadFile(filepath.Join(dir, f))
				t.Logf("== %s (%d bytes)\n%s", f, len(b), tail(b, 6000))
			}
			t.Fatalf("start %d hung", i)
		}
		// Stop when the VM fails to stop
		if err := d.Stop(t.Context(), name); err != nil {
			t.Fatalf("Stop() = %v", err)
		}
		m.CPUs = fixture.VMCPUs
		// Stop when the resize fails
		if err := d.Create(t.Context(), m); err != nil {
			t.Fatalf("Create() = %v", err)
		}
	}
}

// tail hands back the last bytes of a log.
func tail(b []byte, n int) []byte {
	// Keep the end of a long log
	if len(b) > n {
		return b[len(b)-n:]
	}
	return b
}
