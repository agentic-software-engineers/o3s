//go:build integration && windows

package vm_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// The data disk as the guest sees it.
const (
	// dataDevice is the data disk's name in the guest, which the image gives it on every hypervisor.
	dataDevice = "/dev/disk/o3s-data"
	// dataMount is where the guest mounts the data disk.
	dataMount = "/var/lib/o3s-data"
)

// phcReference matches chrony's tracking where its reference is the hypervisor's clock, as the image's check reads it.
var phcReference = regexp.MustCompile(`(?m)^Reference ID.*\(PHC0\)`)

// The hypervisor's clock as the guest follows it.
const (
	// hypervisorClock is the name Hyper-V's time sync service gives the clock it offers the guest.
	hypervisorClock = "hyperv"
	// clockSettle is how long chrony may take to take the hypervisor's clock as its reference, as the image's check
	// gives it.
	clockSettle = time.Minute
	// clockPoll is how long to wait between two looks at chrony's reference.
	clockPoll = 5 * time.Second
)

// A VM boots under HCS for a user who lacks an administrator's rights, with Hyper-V sockets as its one link, tells the
// host it is up, runs commands over SSH on those sockets against the host key the host pinned before its first boot,
// keeps the home's data on its data disk, follows the hypervisor's clock, reaches the listed host through the host's
// proxy, which serves the VM while it runs since Hyper-V sockets bind to a running VM, stops, boots again at a new size
// and a fresh system image, and goes with every file it had.
func TestAVMLivesThroughItsLifeWithHyperVSocketsAlone(t *testing.T) {
	// Skip a run that leaves the base image unnamed
	if os.Getenv("O3S_VM_IMAGE") == "" {
		t.Skip("set O3S_VM_IMAGE to a packed base image to run the VM")
	}
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	name := fixture.VMName
	d := aVM(t, aDriver(t), name)
	m := vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}
	checkErr := vm.Check(d)
	created := time.Now()
	// Stop when the VM fails to be created
	if err := d.Create(t.Context(), m); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	t.Logf("create: %s", time.Since(created).Round(time.Second))

	t.Logf("start to ready: %s", started(t, d).Round(time.Second))
	t.Logf("boot: %s", bootTimes(t, d, name))
	stopServing := servingTheCage(t, d.Vsock(name))
	running, _ := d.Status(t.Context(), name)
	allowed, allowedErr := throughTheProxy(t, d, name, fixture.Host)
	refused, _ := throughTheProxy(t, d, name, fixture.OtherHost)
	built, builtErr := captured(t, d, name, "https://"+fixture.OtherHost+"/")
	beside, besideErr := betweenContainers(t, d, name)
	echoed, echoErr := datagrams(t, d, name)
	missing, dnsErr := resolving(t, d, name, fixture.OtherHost)
	user, userErr := guest(t, d, name, "id", "-un")
	links, linkErr := guest(t, d, name, "sh", "-c", "ip -o link && ls -d /sys/class/net/*/device 2>/dev/null || true")
	mount, mountErr := guest(t, d, name, "sh", "-c", "findmnt -rn -o SOURCE,FSTYPE --target "+dataMount+" && readlink -f "+dataDevice)
	_, writeErr := guest(t, d, name, "sh", "-c", "printf %s '"+fixture.Message+"' > "+dataMount+"/home/kept && sync")
	clocks, tracking, clockErr := followedClock(t, d, name)
	_, markErr := guest(t, d, name, "sudo", "sh", "-c", "printf %s '"+fixture.Message+"' > "+systemMark+" && sync")
	// Let the host's service go before its VM, as a home's host process does
	stopServing()
	stopped := time.Now()
	stopErr := d.Stop(t.Context(), name)
	t.Logf("stop: %s", time.Since(stopped).Round(time.Second))
	after, _ := d.Status(t.Context(), name)
	grown := m
	grown.CPUs++
	resizeErr := d.Create(t.Context(), grown)
	// Keep the machine without its image, as a VM made before images were recorded, so the run's one image counts as new
	withData(t, grown, 2*fixture.VMData)
	staged, stageErr := d.Stage(t.Context(), name)
	t.Logf("start again to ready: %s", started(t, d).Round(time.Second))
	marked, markedErr := guest(t, d, name, "sh", "-c", "test -e "+systemMark+" && echo present || echo absent")
	swapped := recorded(t, name)
	t.Logf("boot again: %s", bootTimes(t, d, name))
	stopServingAgain := servingTheCage(t, d.Vsock(name))
	again, _ := d.Status(t.Context(), name)
	cpus, cpusErr := guest(t, d, name, "nproc")
	kept, keptErr := guest(t, d, name, "cat", dataMount+"/home/kept")
	size, sizeErr := guest(t, d, name, "lsblk", "-bdno", "SIZE", dataDevice)
	allowedAgain, againProxyErr := throughTheProxy(t, d, name, fixture.Host)
	stopServingAgain()
	deleted := time.Now()
	deleteErr := d.Delete(t.Context(), name)
	t.Logf("delete: %s", time.Since(deleted).Round(time.Second))
	gone, _ := d.Status(t.Context(), name)
	_, left := os.Stat(filepath.Join(paths.VMs(), name))

	// Require a host fit to run the VM for this user
	if checkErr != nil {
		t.Errorf("vm.Check() = %v, want a host fit to run the VM", checkErr)
	}
	// Require the VM read as running, stopped, running again and absent, in turn
	if got := []string{running, after, again, gone}; strings.Join(got, " ") != "Running Stopped Running Absent" || stopErr != nil || deleteErr != nil {
		t.Errorf("Status through the VM's life = %v, Stop() = %v, Delete() = %v, want Running Stopped Running Absent", got, stopErr, deleteErr)
	}
	// Require a flow between two containers on one network served on its own route, past the capture
	if besideErr != nil || !strings.HasSuffix(beside, "served\n") {
		t.Errorf("between containers = %v\n%s\nwant the flow served", besideErr, beside)
	}
	// Require the guest's user over SSH on Hyper-V sockets
	if userErr != nil || strings.TrimSpace(user) != "ubuntu" {
		t.Errorf("guest user = %q, %v, want ubuntu", user, userErr)
	}
	// Require loopback among the guest's links, every one of them virtual
	if linkErr != nil || !strings.Contains(links, ": lo:") || strings.Contains(links, "/device") {
		t.Errorf("links in the guest = %v\n%s\nwant loopback and virtual links alone", linkErr, links)
	}
	// Require the data disk mounted under its own name, its file kept through a restart
	if fields := strings.Fields(mount); mountErr != nil || len(fields) != 3 || fields[0] != fields[2] || fields[1] != "ext4" || writeErr != nil || keptErr != nil || kept != fixture.Message {
		t.Errorf("data disk = %q, %v, write %v, kept %q, %v, want %s mounted as ext4 and %q kept", mount, mountErr, writeErr, kept, keptErr, dataDevice, fixture.Message)
	}
	// Require the hypervisor's clock among the guest's clocks, followed by chrony as its reference
	if clockErr != nil || !slices.Contains(strings.Fields(clocks), hypervisorClock) || !phcReference.MatchString(tracking) {
		t.Errorf("clocks = %q, tracking = %v\n%s\nwant %s among the clocks and PHC0 as the reference", clocks, clockErr, tracking, hypervisorClock)
	}
	// Require the restart to boot a fresh system image, recorded with no fallback left, the data disk's file kept
	if markErr != nil || stageErr != nil || !staged || markedErr != nil || strings.TrimSpace(marked) != "absent" || swapped.Image.Sum == "" || swapped.Fallback.Sum != "" {
		t.Errorf("after a swap: mark %v, Stage() = %v, %v, mark %q, %v, image %q, fallback %q, want a staged image booted without the mark and recorded without a fallback", markErr, staged, stageErr, strings.TrimSpace(marked), markedErr, swapped.Image.Sum, swapped.Fallback.Sum)
	}
	// Require the processors and the data disk the VM was resized to after its restart
	if diff := cmp.Diff([]string{strconv.Itoa(grown.CPUs), strconv.Itoa(2 * fixture.VMData)}, []string{strings.TrimSpace(cpus), strings.TrimSpace(size)}); resizeErr != nil || cpusErr != nil || sizeErr != nil || diff != "" {
		t.Errorf("Create() = %v, after a restart %v, %v (-want +got):\n%s", resizeErr, cpusErr, sizeErr, diff)
	}
	// Require the cage's way out through the host, to the listed host alone, before and after a restart
	if allowedErr != nil || allowed != fixture.Reply || !strings.Contains(refused, "403") || againProxyErr != nil || allowedAgain != fixture.Reply {
		t.Errorf("through the proxy: listed %q, %v, unlisted %q, listed after a restart %q, %v, want %q, a 403 and %q", allowed, allowedErr, refused, allowedAgain, againProxyErr, fixture.Reply, fixture.Reply)
	}
	// Require the builds' way out through the host
	if builtErr != nil || built != fixture.Reply {
		t.Errorf("captured to the builds' host = %q, %v, want %q", built, builtErr, fixture.Reply)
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

// followedClock hands back the names of the guest's clocks and chrony's tracking, read once chrony takes the
// hypervisor's clock as its reference or once the time to settle runs out.
func followedClock(t *testing.T, d vm.Driver, name string) (string, string, error) {
	t.Helper()
	settled := time.Now().Add(clockSettle)
	tracking, err := guest(t, d, name, "chronyc", "-n", "tracking")
	// Look again until chrony follows the hypervisor's clock or the time to settle runs out
	for !phcReference.MatchString(tracking) && time.Now().Before(settled) {
		time.Sleep(clockPoll)
		tracking, err = guest(t, d, name, "chronyc", "-n", "tracking")
	}
	clocks, clocksErr := guest(t, d, name, "sh", "-c", "cat /sys/class/ptp/*/clock_name")
	return clocks, tracking, errors.Join(err, clocksErr)
}
