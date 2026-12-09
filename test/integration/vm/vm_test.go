//go:build integration && (linux || darwin)

// Package vm_test boots a home's VM in the real hypervisor, from the base image the run names.
package vm_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// guestUser is the user the base image gives SSH to.
const guestUser = "ubuntu"

// The data disk as the guest sees it.
const (
	// dataDevice is the data disk's name in the guest, after the serial the host gives it.
	dataDevice = "/dev/disk/by-id/virtio-o3s-data"
	// dataMount is where the guest mounts the data disk.
	dataMount = "/var/lib/o3s-data"
	// homeFolder is the home's folder in the guest, which lives on the data disk.
	homeFolder = "/home/ubuntu/o3s"
)

// freed is the size of the file a trim hands back to the host once the guest deletes it.
const freed = 1 << 28

// anO3s builds this o3s for the VM's SSH entry to run as its proxy, and hands back its path.
func anO3s(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "o3s")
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

// bootTimes reads how long each stage of the guest's last boot took, as systemd sums them up.
func bootTimes(t *testing.T, d vm.Driver, name string) string {
	t.Helper()
	out, err := guest(t, d, name, "systemd-analyze", "time")
	// Name a sum the guest fails to give
	if err != nil {
		return fmt.Sprintf("%v: %s", err, out)
	}
	return strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])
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

// A VM boots with vsock as its one link and a balloon that hands its free memory back, tells the host it is up, runs
// commands over SSH on vsock against the host key the host pinned before its first boot, reaches the listed host
// through the host's proxy, stops, boots again at a new size and goes with every file it had.
func TestAVMLivesThroughItsLifeWithVsockAlone(t *testing.T) {
	// Skip a run that leaves the base image unnamed
	if os.Getenv("O3S_VM_IMAGE") == "" {
		t.Skip("set O3S_VM_IMAGE to a packed base image to run the VM")
	}
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	d := aDriver(t)
	name := fixture.VMName
	m := vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}
	t.Cleanup(func() { _ = d.Delete(context.Background(), name) })
	keepingTheVMsLogs(t, name)
	created := time.Now()
	// Stop when the VM fails to be created
	if err := d.Create(t.Context(), m); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	t.Logf("create: %s", time.Since(created).Round(time.Second))

	stopServing := servingTheCage(t, d.Vsock(name))
	t.Logf("start to ready: %s", started(t, d, name).Round(time.Second))
	t.Logf("boot: %s", bootTimes(t, d, name))
	running, _ := d.Status(t.Context(), name)
	allowed, allowedErr := throughTheProxy(t, d, name, fixture.Host)
	refused, _ := throughTheProxy(t, d, name, fixture.OtherHost)
	built, builtErr := throughTheBuildProxy(t, d, name, fixture.OtherHost)
	unbuilt, _ := throughTheBuildProxy(t, d, name, fixture.Host)
	missing, dnsErr := resolving(t, d, name, fixture.OtherHost)
	user, userErr := guest(t, d, name, "id", "-un")
	links, linkErr := guest(t, d, name, "sh", "-c", "ip -o link && ls -d /sys/class/net/*/device 2>/dev/null || true")
	balloon, balloonErr := guest(t, d, name, "ls", "/sys/bus/virtio/drivers/virtio_balloon")
	stopped := time.Now()
	stopErr := d.Stop(t.Context(), name)
	t.Logf("stop: %s", time.Since(stopped).Round(time.Second))
	after, _ := d.Status(t.Context(), name)
	grown := m
	grown.CPUs++
	resizeErr := d.Create(t.Context(), grown)
	t.Logf("start again to ready: %s", started(t, d, name).Round(time.Second))
	t.Logf("boot again: %s", bootTimes(t, d, name))
	again, _ := d.Status(t.Context(), name)
	_, againErr := guest(t, d, name, "true")
	cpus, cpusErr := guest(t, d, name, "nproc")
	allowedAgain, againProxyErr := throughTheProxy(t, d, name, fixture.Host)
	// Let the host's service go before its VM, as a home's host process does
	stopServing()
	deleted := time.Now()
	deleteErr := d.Delete(t.Context(), name)
	t.Logf("delete: %s", time.Since(deleted).Round(time.Second))
	gone, _ := d.Status(t.Context(), name)
	_, left := os.Stat(filepath.Join(paths.VMs(), name))

	// Require the VM read as running, stopped, running again and absent, in turn
	if got := []string{running, after, again, gone}; strings.Join(got, " ") != "Running Stopped Running Absent" || stopErr != nil || deleteErr != nil {
		t.Errorf("Status through the VM's life = %v, Stop() = %v, Delete() = %v, want Running Stopped Running Absent", got, stopErr, deleteErr)
	}
	// Require the guest's user over SSH on vsock, its host key the pinned one before and after a restart
	if userErr != nil || strings.TrimSpace(user) != guestUser || againErr != nil {
		t.Errorf("guest user = %q, %v, after a restart %v, want %s both times", user, userErr, againErr, guestUser)
	}
	// Require loopback among the guest's links, every one of them virtual
	if linkErr != nil || !strings.Contains(links, ": lo:") || strings.Contains(links, "/device") {
		t.Errorf("links in the guest = %v\n%s\nwant loopback and virtual links alone", linkErr, links)
	}
	// Require the balloon's driver bound to its device in the guest
	if balloonErr != nil || !strings.Contains(balloon, "virtio") {
		t.Errorf("ls /sys/bus/virtio/drivers/virtio_balloon = %v\n%s\nwant a device bound", balloonErr, balloon)
	}
	// Require the processors the VM was resized to after its restart
	if resizeErr != nil || cpusErr != nil || strings.TrimSpace(cpus) != strconv.Itoa(grown.CPUs) {
		t.Errorf("Create() = %v, nproc after a restart = %q, %v, want %d", resizeErr, cpus, cpusErr, grown.CPUs)
	}
	// Require the cage's way out through the host, to the listed host alone, before and after a restart
	if allowedErr != nil || allowed != fixture.Reply || !strings.Contains(refused, "403") || againProxyErr != nil || allowedAgain != fixture.Reply {
		t.Errorf("through the proxy: listed %q, %v, unlisted %q, listed after a restart %q, %v, want %q, a 403 and %q", allowed, allowedErr, refused, allowedAgain, againProxyErr, fixture.Reply, fixture.Reply)
	}
	// Require the builds' way out through the host, to the builds' host alone
	if builtErr != nil || built != fixture.Reply || !strings.Contains(unbuilt, "403") {
		t.Errorf("through the builds' proxy: their host %q, %v, the cage's host %q, want %q and a 403", built, builtErr, unbuilt, fixture.Reply)
	}
	// Require the host's dns to answer the cage, an unlisted name as missing
	if dnsErr != nil || missing != dnsmessage.RCodeNameError {
		t.Errorf("dns for an unlisted name = %v, %v, want %v", missing, dnsErr, dnsmessage.RCodeNameError)
	}
	// Require the VM's folder gone
	if !errors.Is(left, fs.ErrNotExist) {
		t.Errorf("the VM's folder after Delete() = %v, want it gone", left)
	}
}

// allocated is how many bytes of a file the host's filesystem holds on disk.
func allocated(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	// Stop when the file fails to show
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info.Sys().(*syscall.Stat_t).Blocks * 512
}

// number runs a command in the VM that prints one number, and hands it back.
func number(t *testing.T, d vm.Driver, name string, args ...string) (int64, error) {
	t.Helper()
	out, err := guest(t, d, name, args...)
	// Hand back a command that fails
	if err != nil {
		return 0, fmt.Errorf("%w: %s", err, out)
	}
	return strconv.ParseInt(strings.TrimSpace(out), 10, 64)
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

// A home's data lives on a disk of its own: the engine's, the runtime's and the home's data sit on it, the stack's images
// load into it at the first boot, its files last through a restart, a trim hands the blocks of a deleted file back to
// the host, and a disk grown while the VM stops shows its size at the next boot.
func TestAHomesDataLivesOnADiskOfItsOwn(t *testing.T) {
	// Skip a run that leaves the base image unnamed
	if os.Getenv("O3S_VM_IMAGE") == "" {
		t.Skip("set O3S_VM_IMAGE to a packed base image to run the VM")
	}
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	d := aDriver(t)
	name := fixture.VMName
	m := vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}
	t.Cleanup(func() { _ = d.Delete(context.Background(), name) })
	keepingTheVMsLogs(t, name)
	// Stop when the VM fails to be created
	if err := d.Create(t.Context(), m); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	data := filepath.Join(paths.VMs(), name, "data.raw")
	started(t, d, name)

	disk, diskErr := guest(t, d, name, "readlink", "-f", dataDevice)
	mounts, mountErr := guest(t, d, name, "sh", "-c", "for p in "+dataMount+" /var/lib/containerd /var/lib/docker /var/lib/sysbox "+homeFolder+`; do findmnt -rn -o SOURCE,FSTYPE --target "$p"; done`)
	_, imagesErr := guest(t, d, name, "sh", "-c", "xargs docker image inspect < /usr/lib/o3s/images.ref")
	_, writeErr := guest(t, d, name, "sh", "-c", "printf %s '"+fixture.Message+"' > "+homeFolder+"/kept && head -c "+strconv.Itoa(freed)+" /dev/urandom > "+homeFolder+"/freed && sync")
	full := allocated(t, data)
	_, trimErr := guest(t, d, name, "sh", "-c", "rm "+homeFolder+"/freed && sync && sudo systemctl start fstrim.service")
	trimmed := allocated(t, data)
	size, sizeErr := number(t, d, name, "sh", "-c", "df -B1 --output=size "+dataMount+" | tail -n 1")
	stopErr := d.Stop(t.Context(), name)
	withData(t, m, 2*fixture.VMData)
	started(t, d, name)
	kept, keptErr := guest(t, d, name, "cat", homeFolder+"/kept")
	device, deviceErr := number(t, d, name, "lsblk", "-bdno", "SIZE", dataDevice)
	grown, grownErr := number(t, d, name, "sh", "-c", "df -B1 --output=size "+dataMount+" | tail -n 1")

	dev := strings.TrimSpace(disk)
	want := []string{dev + " ext4", dev + "[/containerd] ext4", dev + "[/docker] ext4", dev + "[/sysbox] ext4", dev + "[/home] ext4"}
	// Require the data disk mounted with each store and the home's folder a folder on it
	if diff := cmp.Diff(want, strings.Split(strings.TrimSpace(mounts), "\n")); diskErr != nil || mountErr != nil || diff != "" {
		t.Errorf("mounts = %v, %v (-want +got):\n%s", diskErr, mountErr, diff)
	}
	// Require the stack's images in the engine's store on the data disk
	if imagesErr != nil {
		t.Errorf("the stack's images = %v, want them loaded", imagesErr)
	}
	// Require the trim to hand back most of the deleted file's blocks
	if writeErr != nil || trimErr != nil || trimmed > full-freed/2 {
		t.Errorf("allocated after a trim = %d of %d, write %v, trim %v, want at least %d fewer", trimmed, full, writeErr, trimErr, freed/2)
	}
	// Require the file kept through the restart
	if stopErr != nil || keptErr != nil || kept != fixture.Message {
		t.Errorf("after a restart: Stop() = %v, kept %q, %v, want %q", stopErr, kept, keptErr, fixture.Message)
	}
	// Require the disk and its filesystem grown to the size set while the VM stopped
	if deviceErr != nil || device != 2*fixture.VMData || sizeErr != nil || grownErr != nil || grown <= size {
		t.Errorf("grown disk = %d, %v, filesystem %d from %d, %v, %v, want a disk of %d and a larger filesystem", device, deviceErr, grown, size, grownErr, sizeErr, int64(2*fixture.VMData))
	}
}
