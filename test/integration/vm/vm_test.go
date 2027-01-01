//go:build integration && (linux || darwin)

// Package vm_test boots a home's VM in the real hypervisor, from the base image the run names.
package vm_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/clocktest"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// guestUser is the user the base image gives SSH to.
const guestUser = "ubuntu"

// The data disk as the guest sees it.
const (
	// dataDevice is the data disk's name in the guest, which the image gives it on every hypervisor.
	dataDevice = "/dev/disk/o3s-data"
	// dataMount is where the guest mounts the data disk.
	dataMount = "/var/lib/o3s-data"
	// homeFolder is the home's folder in the guest, which lives on the data disk.
	homeFolder = "/home/ubuntu/o3s"
)

// systemMark is a file the test leaves on the VM's system disk, which a swap of the system image drops.
const systemMark = "/etc/o3s-system-mark"

// imagesTagged lists when each of the stack's images was loaded into the engine's store, which a load sets anew.
const imagesTagged = "xargs docker image inspect --format '{{.Metadata.LastTagTime}}' < /usr/lib/o3s/images.ref"

// freed is the size of the file a trim hands back to the host once the guest deletes it.
const freed = 1 << 28

// The guest's clock as it follows the host's.
const (
	// clockSkew is how far the test sets the guest's clock back.
	clockSkew = time.Hour
	// clockTolerance is how far the guest's clock may stand outside the host's over the round trip of a read once it
	// follows the host's again.
	clockTolerance = time.Second
	// clockSettle is how long the guest's clock may take to come back to the host's, a few of the host's samples.
	clockSettle = 45 * time.Second
	// clockPoll is how long to wait between two looks at the guest's clock.
	clockPoll = 2 * time.Second
)

// bootSettle is how long systemd may take to finish starting the guest's units once the guest says it is up.
const bootSettle = 5 * time.Minute

// bootTimes waits for systemd to finish the guest's boot and reads how long each stage of it took, as systemd sums
// them up, beside the state the boot ends in.
func bootTimes(t *testing.T, d vm.Driver, name string) string {
	t.Helper()
	state, err := guest(t, d, name, "timeout", strconv.Itoa(int(bootSettle.Seconds())), "systemctl", "is-system-running", "--wait")
	state = strings.TrimSpace(state)
	// Name a boot that ends in neither a running nor a degraded system
	if err != nil && state != "degraded" {
		return fmt.Sprintf("%v: %s", err, state)
	}
	// Name the units behind a degraded boot and the slowest ones
	if state == "degraded" {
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

// A VM boots with vsock as its one link and a balloon that hands its free memory back, tells the host it is up, runs
// commands over SSH on vsock against the host key the host pinned before its first boot, brings its clock back to the
// host's once it is set off, reaches the listed host through the host's proxy, stops, boots again at a new size and
// goes with every file it had.
func TestAVMLivesThroughItsLifeWithVsockAlone(t *testing.T) {
	// Skip a run that leaves the base image unnamed
	if os.Getenv("O3S_VM_IMAGE") == "" {
		t.Skip("set O3S_VM_IMAGE to a packed base image to run the VM")
	}
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	name := fixture.VMName
	d := aVM(t, aDriver(t), name)
	m := vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}
	created := time.Now()
	// Stop when the VM fails to be created
	if err := d.Create(t.Context(), m); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	t.Logf("create: %s", time.Since(created).Round(time.Second))

	stopServing := servingTheCage(t, d.Vsock(name))
	t.Logf("start to ready: %s", started(t, d).Round(time.Second))
	t.Logf("boot: %s", bootTimes(t, d, name))
	running, _ := d.Status(t.Context(), name)
	allowed, allowedErr := throughTheProxy(t, d, name, fixture.Host)
	refused, _ := throughTheProxy(t, d, name, fixture.OtherHost)
	built, builtErr := captured(t, d, name, "https://"+fixture.OtherHost+"/")
	unbuilt, unbuiltErr := captured(t, d, name, "https://"+fixture.Host+"/")
	literal, literalErr := captured(t, d, name, "https://"+fixture.Address+"/")
	beside, besideErr := betweenContainers(t, d, name)
	echoed, echoErr := datagrams(t, d, name)
	missing, dnsErr := resolving(t, d, name, fixture.OtherHost)
	user, userErr := guest(t, d, name, "id", "-un")
	links, linkErr := guest(t, d, name, "sh", "-c", "ip -o link && ls -d /sys/class/net/*/device 2>/dev/null || true")
	balloon, balloonErr := guest(t, d, name, "ls", "/sys/bus/virtio/drivers/virtio_balloon")
	off, clockErr := followsTheHostsClock(t, d, name)
	stopped := time.Now()
	stopErr := d.Stop(t.Context(), name)
	t.Logf("stop: %s", time.Since(stopped).Round(time.Second))
	after, _ := d.Status(t.Context(), name)
	grown := m
	grown.CPUs++
	resizeErr := d.Create(t.Context(), grown)
	t.Logf("start again to ready: %s", started(t, d).Round(time.Second))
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
	// Require the guest's clock back beside the host's once it was set off
	if clockErr != nil || off.Abs() > clockTolerance {
		t.Errorf("the guest's clock %v off the host's beyond the read's round trip, %v, want within %v", off, clockErr, clockTolerance)
	}
	// Require the processors the VM was resized to after its restart
	if resizeErr != nil || cpusErr != nil || strings.TrimSpace(cpus) != strconv.Itoa(grown.CPUs) {
		t.Errorf("Create() = %v, nproc after a restart = %q, %v, want %d", resizeErr, cpus, cpusErr, grown.CPUs)
	}
	// Require the cage's way out through the host, to the listed host alone, before and after a restart
	if allowedErr != nil || allowed != fixture.Reply || !strings.Contains(refused, "403") || againProxyErr != nil || allowedAgain != fixture.Reply {
		t.Errorf("through the proxy: listed %q, %v, unlisted %q, listed after a restart %q, %v, want %q, a 403 and %q", allowed, allowedErr, refused, allowedAgain, againProxyErr, fixture.Reply, fixture.Reply)
	}
	// Require the VM's own flows captured to the host, reaching the builds' host alone, a name or an address
	// the builds lack refused
	if builtErr != nil || built != fixture.Reply || unbuiltErr == nil || literalErr == nil {
		t.Errorf("captured: the builds' host %q, %v, the cage's host %q, %v, an address %q, %v, want %q and two refusals", built, builtErr, unbuilt, unbuiltErr, literal, literalErr, fixture.Reply)
	}
	// Require a flow between two containers on one network served on its own route, past the capture
	if besideErr != nil || !strings.HasSuffix(beside, "served\n") {
		t.Errorf("between containers = %v\n%s\nwant the flow served", besideErr, beside)
	}
	// Require the datagrams of the VM and of a container carried to the builds' host and back, twice each
	if want := strings.Repeat(fixture.Message+"\n", 4); echoErr != nil || echoed != want {
		t.Errorf("datagrams = %v\n%q\nwant %q", echoErr, echoed, want)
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

// followsTheHostsClock sets the guest's clock back and hands back how far it stands from the host's once it comes back
// within the tolerance, or once the time to settle runs out.
func followsTheHostsClock(t *testing.T, d vm.Driver, name string) (time.Duration, error) {
	t.Helper()
	back := strconv.FormatInt(time.Now().Add(-clockSkew).Unix(), 10)
	// Hand back a clock the guest fails to set
	if out, err := guest(t, d, name, "sudo", "date", "-s", "@"+back); err != nil {
		return 0, fmt.Errorf("%w: %s", err, out)
	}
	settled := time.Now().Add(clockSettle)
	off, err := clockOffset(t, d, name)
	// Look again until the guest's clock comes back or the time to settle runs out
	for (err != nil || off.Abs() > clockTolerance) && time.Now().Before(settled) {
		time.Sleep(clockPoll)
		off, err = clockOffset(t, d, name)
	}
	return off, err
}

// clockOffset reads the guest's clock and hands back how far it stands outside the host's clock over the round trip of
// the read, as the guest reads its clock at some moment between the command's start and its end.
func clockOffset(t *testing.T, d vm.Driver, name string) (time.Duration, error) {
	t.Helper()
	before := time.Now()
	out, err := guest(t, d, name, "date", "+%s%N")
	after := time.Now()
	// Hand back a clock the guest fails to read
	if err != nil {
		return 0, fmt.Errorf("%w: %s", err, out)
	}
	nsec, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	// Hand back a reading that names no time
	if err != nil {
		return 0, err
	}
	return clocktest.Off(before, after, time.Unix(0, nsec)), nil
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

// A home's data lives on a disk of its own: the engine's, the runtime's and the home's data sit on it, the stack's images
// load into it at the first boot, its files and the stack's images last through a restart that swaps the VM's system
// image for a fresh one, a trim hands the blocks of a deleted file back to the host, and a disk grown while the VM
// stops shows its size at the next boot.
func TestAHomesDataLivesOnADiskOfItsOwn(t *testing.T) {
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
	data := filepath.Join(paths.VMs(), name, "data.raw")
	started(t, d)

	disk, diskErr := guest(t, d, name, "readlink", "-f", dataDevice)
	mounts, mountErr := guest(t, d, name, "sh", "-c", "for p in "+dataMount+" /var/lib/containerd /var/lib/docker /var/lib/sysbox "+homeFolder+`; do findmnt -rn -o SOURCE,FSTYPE --target "$p"; done`)
	_, imagesErr := guest(t, d, name, "sh", "-c", "xargs docker image inspect < /usr/lib/o3s/images.ref")
	_, writeErr := guest(t, d, name, "sh", "-c", "printf %s '"+fixture.Message+"' > "+homeFolder+"/kept && head -c "+strconv.Itoa(freed)+" /dev/urandom > "+homeFolder+"/freed && sync")
	full := allocated(t, data)
	_, trimErr := guest(t, d, name, "sh", "-c", "rm "+homeFolder+"/freed && sync && sudo systemctl start fstrim.service")
	trimmed := allocated(t, data)
	size, sizeErr := number(t, d, name, "sh", "-c", "df -B1 --output=size "+dataMount+" | tail -n 1")
	loaded, loadedErr := guest(t, d, name, "sh", "-c", imagesTagged)
	_, markErr := guest(t, d, name, "sudo", "sh", "-c", "printf %s '"+fixture.Message+"' > "+systemMark+" && sync")
	stopErr := d.Stop(t.Context(), name)
	// Keep the machine without its image, as a VM made before images were recorded, so the run's one image counts as new
	withData(t, m, 2*fixture.VMData)
	staged, stageErr := d.Stage(t.Context(), name)
	started(t, d)
	kept, keptErr := guest(t, d, name, "cat", homeFolder+"/kept")
	marked, markedErr := guest(t, d, name, "sh", "-c", "test -e "+systemMark+" && echo present || echo absent")
	reloaded, reloadedErr := guest(t, d, name, "sh", "-c", imagesTagged)
	swapped := recorded(t, name)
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
	// Require the restart to boot a fresh system image, recorded with no fallback left
	if markErr != nil || stageErr != nil || !staged || markedErr != nil || strings.TrimSpace(marked) != "absent" || swapped.Image == "" || swapped.Fallback != "" {
		t.Errorf("after a swap: mark %v, Stage() = %v, %v, mark %q, %v, image %q, fallback %q, want a staged image booted without the mark and recorded without a fallback", markErr, staged, stageErr, strings.TrimSpace(marked), markedErr, swapped.Image, swapped.Fallback)
	}
	// Require the stack's images kept on the data disk, loaded at the first boot alone
	if loadedErr != nil || reloadedErr != nil || loaded != reloaded {
		t.Errorf("the stack's images loaded at %q, %v, and after a swap at %q, %v, want them kept as loaded", loaded, loadedErr, reloaded, reloadedErr)
	}
	// Require the disk and its filesystem grown to the size set while the VM stopped
	if deviceErr != nil || device != 2*fixture.VMData || sizeErr != nil || grownErr != nil || grown <= size {
		t.Errorf("grown disk = %d, %v, filesystem %d from %d, %v, %v, want a disk of %d and a larger filesystem", device, deviceErr, grown, size, grownErr, sizeErr, int64(2*fixture.VMData))
	}
}
