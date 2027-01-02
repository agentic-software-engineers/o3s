//go:build linux

package vm

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// aHypervisorProcess starts a process that stands for the VM's hypervisor, named by its API socket as the hypervisor
// is, records it in the VM's folder, and ends it with the test. Its channel closes once the process ends.
func aHypervisorProcess(t *testing.T, dir string) (*exec.Cmd, chan struct{}) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sh", "-c", "while sleep 1; do :; done", "hypervisor", "--api-socket", "path="+filepath.Join(dir, apiSocket)) //nolint:gosec // the test runs a loop of its own, named by a path it builds
	// Stop when the process fails to start
	if err := cmd.Start(); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	ended := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(ended)
	}()
	_ = os.WriteFile(filepath.Join(dir, pidFile), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
	// Hand the process over once it reads as the hypervisor
	for !running(cmd.Process.Pid, dir) {
		time.Sleep(time.Millisecond)
	}
	return cmd, ended
}

// The hypervisor boots the VM from its disk, its data disk and a read-only seed, with vsock as its one device to the host,
// a balloon that hands the guest's free memory back to the host, and its sockets and logs in the VM's folder.
func TestCommandBootsWithVsockAlone(t *testing.T) {
	dir := filepath.Join(fixture.HomeDir, fixture.VMName)
	m := Machine{Name: fixture.VMName, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}

	got := command(dir, fixture.LogFile, m)

	want := []string{
		"--api-socket", "path=" + filepath.Join(dir, "ch.sock"),
		"--cpus", "boot=" + strconv.Itoa(fixture.VMCPUs),
		"--memory", "size=" + strconv.Itoa(fixture.VMMemory>>20) + "M",
		"--firmware", fixture.LogFile,
		"--disk",
		"path=" + filepath.Join(dir, "disk.raw") + ",image_type=raw",
		"path=" + filepath.Join(dir, "data.raw") + ",image_type=raw,sparse=on,serial=o3s-data,id=data",
		"path=" + filepath.Join(dir, "seed.img") + ",image_type=raw,readonly=on",
		"--vsock", "cid=3,socket=" + filepath.Join(dir, "vm.vsock"),
		"--balloon", "size=0,free_page_reporting=on",
		"--serial", "file=" + filepath.Join(dir, "serial.log"),
		"--console", "off",
		"--log-file", filepath.Join(dir, "ch.log"),
	}
	// Require the whole command line
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("command() (-want +got):\n%s", diff)
	}
}

// A VM that exists takes the processors and memory of the machine it is created with again at its next start, its
// disks kept at the sizes they have.
func TestCreateResizesAVMThatExists(t *testing.T) {
	dir := aVM(t)
	made := Machine{Name: fixture.VMName, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}
	spec, _ := json.Marshal(made)
	_ = os.WriteFile(filepath.Join(dir, machineFile), spec, 0o600)

	err := CloudHypervisor{}.Create(t.Context(), Machine{Name: fixture.VMName, CPUs: 2 * fixture.VMCPUs, Memory: 2 * fixture.VMMemory, Disk: 2 * fixture.VMDisk, Data: 2 * fixture.VMData})

	var got Machine
	data, _ := os.ReadFile(filepath.Join(dir, machineFile))
	_ = json.Unmarshal(data, &got)
	want := Machine{Name: fixture.VMName, CPUs: 2 * fixture.VMCPUs, Memory: 2 * fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}
	// Require the new processors and memory beside the disks' own sizes
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Create() = %v, machine (-want +got):\n%s", err, diff)
	}
}

// A VM yet to be created reads as absent.
func TestStatusOfAMissingVMIsAbsent(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	got, err := CloudHypervisor{}.Status(t.Context(), fixture.VMName)

	// Require the VM read as absent
	if err != nil || got != "Absent" {
		t.Errorf("Status() = %q, %v, want Absent", got, err)
	}
}

// A VM whose hypervisor is gone reads as stopped, and the record of the process that is gone goes too.
func TestStatusOfAStalePIDFileIsStopped(t *testing.T) {
	dir := aVM(t)
	cmd, ended := aHypervisorProcess(t, dir)
	_ = cmd.Process.Kill()
	<-ended

	got, err := CloudHypervisor{}.Status(t.Context(), fixture.VMName)

	_, gone := os.Stat(filepath.Join(dir, pidFile))
	// Require the VM read as stopped and the record removed
	if err != nil || got != "Stopped" || !errors.Is(gone, fs.ErrNotExist) {
		t.Errorf("Status() = %q, %v, record %v, want Stopped and the record removed", got, err, gone)
	}
}

// A VM whose hypervisor runs reads as the hypervisor names its state.
func TestStatusOfARunningVMIsRunning(t *testing.T) {
	dir := aVM(t)
	aHypervisorProcess(t, dir)
	serveHypervisor(t, filepath.Join(dir, apiSocket), map[string]answer{"GET /api/v1/vm.info": {http.StatusOK, `{"state":"Running"}`}})

	got, err := CloudHypervisor{}.Status(t.Context(), fixture.VMName)

	// Require the VM read as running
	if err != nil || got != "Running" {
		t.Errorf("Status() = %q, %v, want Running", got, err)
	}
}

// A VM that powers off at the power button stops there, its record and sockets removed.
func TestStopPressesThePowerButton(t *testing.T) {
	dir := aVM(t)
	cmd, _ := aHypervisorProcess(t, dir)
	f := serveHypervisor(t, filepath.Join(dir, apiSocket), map[string]answer{"PUT /api/v1/vm.power-button": {status: http.StatusNoContent}})
	f.mu.Lock()
	f.onRequest = func() { _ = cmd.Process.Kill() }
	f.mu.Unlock()

	err := CloudHypervisor{grace: time.Minute}.Stop(t.Context(), fixture.VMName)

	left, _ := filepath.Glob(filepath.Join(dir, "ch.*"))
	// Require the power button alone, with the record and sockets removed
	if diff := cmp.Diff([]string{"PUT /api/v1/vm.power-button"}, f.taken()); err != nil || diff != "" || len(left) != 0 {
		t.Errorf("Stop() = %v, left %v (-want +got):\n%s", err, left, diff)
	}
}

// A VM that keeps running past the power button and the hypervisor's shutdown has its hypervisor ended.
func TestStopEndsAVMThatKeepsRunning(t *testing.T) {
	dir := aVM(t)
	_, ended := aHypervisorProcess(t, dir)
	f := serveHypervisor(t, filepath.Join(dir, apiSocket), map[string]answer{
		"PUT /api/v1/vm.power-button": {status: http.StatusNoContent},
		"PUT /api/v1/vmm.shutdown":    {status: http.StatusNoContent},
	})

	err := CloudHypervisor{grace: time.Millisecond, settle: time.Millisecond}.Stop(t.Context(), fixture.VMName)

	left, _ := filepath.Glob(filepath.Join(dir, "ch.*"))
	// Require both requests, with the record and sockets removed
	if diff := cmp.Diff([]string{"PUT /api/v1/vm.power-button", "PUT /api/v1/vmm.shutdown"}, f.taken()); err != nil || diff != "" || len(left) != 0 {
		t.Errorf("Stop() = %v, left %v (-want +got):\n%s", err, left, diff)
	}
	// Require the process ended
	select {
	case <-ended:
	case <-time.After(time.Minute):
		t.Errorf("Stop() left the hypervisor running")
	}
}

// The pins hand over the hypervisor and the firmware of the architecture asked for.
func TestHypervisorPinsTakeTheArchitecturesOwn(t *testing.T) {
	pins := map[string]string{
		"CLOUD_HYPERVISOR_AMD64":                 "https://" + fixture.Host + "/amd64/cloud-hypervisor",
		"CLOUD_HYPERVISOR_AMD64_SHA256":          "amd64-hypervisor-sum",
		"CLOUD_HYPERVISOR_ARM64":                 "https://" + fixture.Host + "/arm64/cloud-hypervisor",
		"CLOUD_HYPERVISOR_ARM64_SHA256":          "arm64-hypervisor-sum",
		"CLOUD_HYPERVISOR_FIRMWARE_AMD64":        "https://" + fixture.Host + "/amd64/firmware",
		"CLOUD_HYPERVISOR_FIRMWARE_AMD64_SHA256": "amd64-firmware-sum",
		"CLOUD_HYPERVISOR_FIRMWARE_ARM64":        "https://" + fixture.Host + "/arm64/firmware",
		"CLOUD_HYPERVISOR_FIRMWARE_ARM64_SHA256": "arm64-firmware-sum",
	}

	binary, firmware, err := hypervisorPins(pins, "arm64")

	want := []pin{
		{url: "https://" + fixture.Host + "/arm64/cloud-hypervisor", sum: "arm64-hypervisor-sum"},
		{url: "https://" + fixture.Host + "/arm64/firmware", sum: "arm64-firmware-sum"},
	}
	// Require the arm64 hypervisor and firmware
	if diff := cmp.Diff(want, []pin{binary, firmware}, cmp.AllowUnexported(pin{})); err != nil || diff != "" {
		t.Errorf("hypervisorPins() = %v (-want +got):\n%s", err, diff)
	}
}

// An architecture the pins lack a firmware for is turned away as unpinned.
func TestHypervisorPinsTurnAwayAnArchitectureThePinsLack(t *testing.T) {
	pins := map[string]string{
		"CLOUD_HYPERVISOR_ARM64":        "https://" + fixture.Host + "/arm64/cloud-hypervisor",
		"CLOUD_HYPERVISOR_ARM64_SHA256": "arm64-hypervisor-sum",
	}

	_, _, err := hypervisorPins(pins, "arm64")

	// Require the failure that names an unpinned architecture
	if !errors.Is(err, errUnpinned) {
		t.Errorf("hypervisorPins() = %v, want %v", err, errUnpinned)
	}
}

// Every architecture a release builds the image for pins a hypervisor and a firmware, each with its checksum.
func TestEveryImageArchitecturePinsItsHypervisor(t *testing.T) {
	pins := Versions()

	// Check each architecture the release builds the image for
	for _, arch := range []string{"amd64", "arm64"} {
		binary, firmware, err := hypervisorPins(pins, arch)
		// Report an architecture that lacks a download or a checksum
		if err != nil || binary.url == "" || binary.sum == "" || firmware.url == "" || firmware.sum == "" {
			t.Errorf("hypervisorPins(%q) = %+v, %+v, %v, want both pinned with checksums", arch, binary, firmware, err)
		}
	}
}

// A user without KVM is told the one step that opens it, in the menu's row and in the error init stops with alike,
// with the new login the group takes effect at.
func TestAMissingKVMNamesTheGroupStep(t *testing.T) {
	got := kvmNeed(false)

	// Require the step in the row and in the error, the error still marked as missing KVM
	for _, said := range []string{got.Says, got.Err.Error()} {
		// Report a text that leaves the step out
		if !strings.Contains(said, KVMStep) || !strings.Contains(said, "log in again") {
			t.Errorf("kvmNeed(false) says %q, want %q with the new login", said, KVMStep)
		}
	}
	// Require the error marked as missing KVM, and KVM met where it is open
	if !errors.Is(got.Err, ErrNoKVM) || got.Met || !kvmNeed(true).Met {
		t.Errorf("kvmNeed() = %+v and %+v, want missing with ErrNoKVM, then met", got, kvmNeed(true))
	}
}

// The docs name the same group step the need names, so the install page and init agree.
func TestTheDocsNameTheKVMStep(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "..", "docs", "content", "index.mdx"))
	// Require the page to name the step
	if err != nil || !strings.Contains(string(page), KVMStep) {
		t.Errorf("docs/content/index.mdx = %v, want it to name %q", err, KVMStep)
	}
}
