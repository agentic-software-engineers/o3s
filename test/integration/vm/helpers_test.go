//go:build integration && (linux || darwin || windows)

package vm_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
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
	if out, err := stacktest.GoBuild(t, nil, "-o", path, "./cmd/o3s"); err != nil {
		t.Fatalf("Setup: go build = %v\n%s", err, out)
	}
	return path
}

// systemMark is a file the test leaves on the VM's system disk, which a swap of the system image drops.
const systemMark = "/etc/o3s-system-mark"

// reportShare is the share of the time left to go test's deadline a VM test keeps, past its steps' deadline, to report
// the step that stalled and run its cleanups, the VM's deletion among them.
const reportShare = 10

// aVM sets up a test of the named VM in the real hypervisor: it deletes the VM at the test's end, keeping its logs
// where the test fails, and hands back the driver the test runs its steps through, each bounded by the test's
// deadline.
func aVM(t *testing.T, d vm.Driver, name string) vm.Driver {
	t.Helper()
	t.Cleanup(func() { _ = d.Delete(context.Background(), name) })
	keepingTheVMsLogs(t, d, name)
	end, ok := t.Deadline()
	return steps{
		Driver:   d,
		deadline: stepsDeadline(end, ok, time.Now()),
		stalled:  func(step string) { t.Errorf("%s stalled until the test's deadline", step) },
	}
}

// stepsDeadline is when a VM test's steps end, a share of the time left ahead of go test's deadline, and no time at
// all where go test runs without one.
func stepsDeadline(end time.Time, ok bool, now time.Time) time.Time {
	// Leave the steps unbounded where go test runs without a deadline
	if !ok {
		return time.Time{}
	}
	return end.Add(-end.Sub(now) / reportShare)
}

// steps is a driver whose every step ends at the deadline, naming the step under way when it comes as the one that
// stalled.
type steps struct {
	vm.Driver
	deadline time.Time
	stalled  func(step string)
}

// run runs the step under the deadline and names it where it was under way when the deadline came.
func (s steps) run(ctx context.Context, step string, do func(context.Context) error) error {
	// Run the step as it is where the test has no deadline
	if s.deadline.IsZero() {
		return do(ctx)
	}
	began := time.Now()
	ctx, cancel := context.WithDeadline(ctx, s.deadline)
	defer cancel()
	err := do(ctx)
	// Name the step that spans the deadline
	if began.Before(s.deadline) && !time.Now().Before(s.deadline) {
		s.stalled(step)
	}
	return err
}

// Status reads where the VM stands, within the deadline.
func (s steps) Status(ctx context.Context, name string) (string, error) {
	var status string
	err := s.run(ctx, fmt.Sprintf("Status(%q)", name), func(ctx context.Context) error {
		var err error
		status, err = s.Driver.Status(ctx, name)
		return err
	})
	return status, err
}

// Create makes the VM, within the deadline.
func (s steps) Create(ctx context.Context, m vm.Machine) error {
	return s.run(ctx, fmt.Sprintf("Create(%q)", m.Name), func(ctx context.Context) error { return s.Driver.Create(ctx, m) })
}

// Start boots the VM, within the deadline.
func (s steps) Start(ctx context.Context, name string) error {
	return s.run(ctx, fmt.Sprintf("Start(%q)", name), func(ctx context.Context) error { return s.Driver.Start(ctx, name) })
}

// Exec runs the command in the VM, within the deadline.
func (s steps) Exec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error {
	return s.run(ctx, fmt.Sprintf("Exec(%q)", args), func(ctx context.Context) error {
		return s.Driver.Exec(ctx, name, in, out, errOut, args...)
	})
}

// Stop powers the VM off, within the deadline.
func (s steps) Stop(ctx context.Context, name string) error {
	return s.run(ctx, fmt.Sprintf("Stop(%q)", name), func(ctx context.Context) error { return s.Driver.Stop(ctx, name) })
}

// Stage readies the release's image beside the VM's own, within the deadline.
func (s steps) Stage(ctx context.Context, name string) (bool, error) {
	var staged bool
	err := s.run(ctx, fmt.Sprintf("Stage(%q)", name), func(ctx context.Context) error {
		var err error
		staged, err = s.Driver.Stage(ctx, name)
		return err
	})
	return staged, err
}

// Delete removes the VM, within the deadline.
func (s steps) Delete(ctx context.Context, name string) error {
	return s.run(ctx, fmt.Sprintf("Delete(%q)", name), func(ctx context.Context) error { return s.Driver.Delete(ctx, name) })
}

// journalWait is how long a failed test waits for its VM's journal, which a guest out of reach never hands over.
const journalWait = time.Minute

// keepingTheVMsLogs copies the VM's logs, its console's among them, and a running guest's journal and kernel log into a
// folder by the test's name in the folder the run names, where the test fails, ahead of the VM's removal.
func keepingTheVMsLogs(t *testing.T, d vm.Driver, name string) {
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
		// Leave a VM that stands still without a journal
		if status, err := d.Status(context.Background(), name); err != nil || status != vm.StatusRunning {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), journalWait)
		defer cancel()
		// Note a journal the guest fails to hand over
		if err := vm.Journal(ctx, d, name, folder); err != nil {
			t.Logf("keep the VM's journal: %v", err)
		}
	})
}

// started starts the test's VM and waits for the stack's images to load in it, and hands back how long the guest took to
// say it is up.
func started(t *testing.T, d vm.Driver) time.Duration {
	t.Helper()
	start := time.Now()
	// Stop when the VM fails to come up
	if err := d.Start(t.Context(), fixture.VMName); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	took := time.Since(start)
	// Stop when the images fail to load
	if out, err := guest(t, d, fixture.VMName, "sudo", "systemctl", "start", vm.ImagesUnit); err != nil {
		t.Fatalf("load the stack's images = %v\n%s", err, out)
	}
	return took
}

// guest runs a command in the VM and hands back what it printed.
func guest(t *testing.T, d vm.Driver, name string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := d.Exec(t.Context(), name, nil, &out, &out, args...)
	return out.String(), err
}

// bootSettle is how long systemd may take to finish starting the guest's units once the guest says it is up.
const bootSettle = 5 * time.Minute

// bootTimes waits for systemd to finish the guest's boot, requires every unit of it up, and reads how long each stage of
// it took, as systemd sums them up, beside the state the boot ends in.
func bootTimes(t *testing.T, d vm.Driver, name string) string {
	t.Helper()
	state, err := guest(t, d, name, "timeout", strconv.Itoa(int(bootSettle.Seconds())), "systemctl", "is-system-running", "--wait")
	state = strings.TrimSpace(state)
	// Require a system with every unit up, and name the units that failed and the slowest ones otherwise
	if err != nil || state != "running" {
		t.Errorf("the guest's boot ends %q, %v, want running", state, err)
		units(t, d, name)
	}
	out, err := guest(t, d, name, "systemd-analyze", "time")
	// Name a sum the guest fails to give
	if err != nil {
		return fmt.Sprintf("%v: %s", err, out)
	}
	return state + ": " + strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])
}

// slowest is how many of the units that took longest to start the log names.
const slowest = 10

// units logs the units that failed in the guest's boot and the ones that took longest to start, so a degraded boot
// names its cause.
func units(t *testing.T, d vm.Driver, name string) {
	t.Helper()
	failed, err := guest(t, d, name, "systemctl", "--failed", "--no-legend", "--plain", "--no-pager")
	t.Logf("failed units: %v\n%s", err, strings.TrimSpace(failed))
	blame, err := guest(t, d, name, "systemd-analyze", "blame", "--no-pager")
	lines := strings.Split(strings.TrimSpace(blame), "\n")
	t.Logf("slowest units: %v\n%s", err, strings.Join(lines[:min(slowest, len(lines))], "\n"))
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

// recorded reads the machine a VM's folder records.
func recorded(t *testing.T, name string) vm.Machine {
	t.Helper()
	var m vm.Machine
	spec, err := os.ReadFile(filepath.Join(paths.VMs(), name, "machine.json"))
	// Stop when the machine fails to read
	if err := errors.Join(err, json.Unmarshal(spec, &m)); err != nil {
		t.Fatalf("read the machine: %v", err)
	}
	return m
}
