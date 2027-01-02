//go:build linux

package vm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// The files of the hypervisor's process in a VM's folder.
const (
	pidFile   = "ch.pid"
	apiSocket = "ch.sock"
	chLog     = "ch.log"
	stdoutLog = "ch.stdout.log"
	stderrLog = "ch.stderr.log"
)

// guestCID is the vsock address the VM takes, the first one a guest may hold.
const guestCID = 3

// startTimeout is how long a starting hypervisor has to run its VM.
const startTimeout = 30 * time.Second

// ErrNoKVM marks a Linux host whose user lacks KVM, which runs the home's VM there.
var ErrNoKVM = errors.New("this machine's user lacks read and write access to /dev/kvm, which runs the home's VM on Linux")

// errUnpinned marks an architecture versions.env pins no hypervisor or firmware for.
var errUnpinned = errors.New("versions.env pins no hypervisor or firmware for this architecture")

// pin is a download versions.env pins, where it lives and the checksum it carries.
type pin struct {
	url string
	sum string
}

// CloudHypervisor runs each home's VM in a hypervisor process of its own, which keeps running after o3s ends, with
// vsock as the VM's one device to the host.
type CloudHypervisor struct {
	// Proxy is the o3s an SSH client runs to reach the VM, this o3s where empty.
	Proxy string
	// grace is how long a VM has to power off at the power button, the default where empty.
	grace time.Duration
	// settle is how long each later step of a stop waits for the hypervisor to end, the default where empty.
	settle time.Duration
}

// Native is the driver this host system runs a home's VM with.
type Native = CloudHypervisor

// CloudHypervisor is a driver on Linux.
var _ Driver = CloudHypervisor{}

// Engine names the engine homes record for this driver.
func (CloudHypervisor) Engine() string { return homes.CloudHypervisor }

// KVMStep is the one step that opens KVM to the user on Linux: joining the kvm group, which owns /dev/kvm.
const KVMStep = "sudo usermod -aG kvm $USER"

// Needs names what this host needs to run the VMs: KVM open to the user.
func (CloudHypervisor) Needs() []need.Need {
	return []need.Need{kvmNeed(unix.Access("/dev/kvm", unix.R_OK|unix.W_OK) == nil)}
}

// kvmNeed is KVM as a need: met where /dev/kvm is open to the user, and otherwise the group step that opens it, which
// takes effect at the user's next login.
func kvmNeed(open bool) need.Need {
	// Name KVM met where it is open
	if open {
		return need.Need{Name: "/dev/kvm", Met: true, Says: "KVM open to you"}
	}
	fix := KVMStep + ", then log in again"
	return need.Need{Name: "/dev/kvm", Says: "fix: " + fix, Err: fmt.Errorf("%w, fix: %s so the kvm group takes effect", ErrNoKVM, fix)}
}

// Vsock is the host side of the VM's vsock device, in the VM's folder.
func (CloudHypervisor) Vsock(name string) relay.VsockHost {
	return relay.VsockHost{Socket: filepath.Join(vmDir(name), vsockSocket)}
}

// Create makes the VM's keys, its seed, its empty data disk and its disk from the base image, grown to the machine's
// size, and gives a VM that already exists the machine's processors and memory for its next start. The disk comes last,
// so a VM reads as created once all of it is in place.
func (c CloudHypervisor) Create(ctx context.Context, m Machine) error {
	return create(ctx, m)
}

// Start grows the VM's data disk to the machine's size, boots the VM in a hypervisor of its own, which keeps running
// after the caller ends, and waits until the guest says it is up. A VM with a staged image boots it, and boots its
// earlier image again where the new one fails to come up. A VM that runs already stays as it is.
func (c CloudHypervisor) Start(ctx context.Context, name string) error {
	status, err := c.Status(ctx, name)
	// Hand back a VM whose state stays unknown
	if err != nil {
		return err
	}
	// Leave a running VM as it is, and turn away one yet to be created
	switch status {
	case StatusRunning:
		return nil
	case StatusAbsent:
		return fmt.Errorf("%w: %s", ErrAbsent, name)
	}
	dir := vmDir(name)
	return bootRoot(ctx, dir, rootsIn(dir, diskFile), func(ctx context.Context) error {
		return c.boot(ctx, name)
	}, func(ctx context.Context) error {
		return c.Stop(ctx, name)
	})
}

// NewImage reports whether the running release ships the VM a base image other than the one it boots or has staged.
func (CloudHypervisor) NewImage(ctx context.Context, name string) (bool, error) {
	return newImage(ctx, name, diskFile)
}

// Waiting reads what the VM's record says of the image it takes at its next start.
func (CloudHypervisor) Waiting(_ context.Context, name string) (Waiting, error) {
	return waiting(name, diskFile)
}

// CheckUrgent asks the registry what urgent fix the VM's staged image brings, and records it.
func (CloudHypervisor) CheckUrgent(ctx context.Context, name string) (Waiting, error) {
	return checkUrgent(ctx, name, diskFile)
}

// Stage makes a root disk from the running release's base image beside the one the VM boots, which the VM takes at its
// next start, and reports whether a new image waits.
func (CloudHypervisor) Stage(ctx context.Context, name string) (bool, error) {
	return stage(ctx, name, diskFile, dataFile, func(ctx context.Context) (string, Base, error) {
		return baseImage(ctx, currentImage)
	}, cloneDisk)
}

// boot starts a created VM's hypervisor and waits until the guest says it is up.
func (c CloudHypervisor) boot(ctx context.Context, name string) error {
	binary, firmware, err := hypervisor(ctx)
	// Hand back a hypervisor out of reach
	if err != nil {
		return err
	}
	proxy, err := self(c.Proxy)
	// Hand back an o3s that fails to find itself
	if err != nil {
		return err
	}
	dir := vmDir(name)
	removeSockets(dir)
	m, ready, err := prepare(dir, name, proxy, c.Vsock(name))
	// Hand back a VM that fails to get ready to start
	if err != nil {
		return err
	}
	defer ready.Close()
	ended, err := spawn(dir, binary, command(dir, firmware, m))
	// Hand back a hypervisor that fails to start
	if err != nil {
		return err
	}
	// Hand back a hypervisor that fails to run the VM
	if err := awaitRunning(ctx, dir, ended); err != nil {
		return err
	}
	return awaitReady(ctx, ready, ended, func() error { return endedEarly(dir) }, readyTimeout)
}

// Exec runs a command in the VM over SSH through the VM's own entry, with a terminal where the caller's input is one,
// and hands back the command's failure.
func (CloudHypervisor) Exec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error {
	return sshExec(ctx, name, in, out, errOut, args...)
}

// awaitRunning waits until the hypervisor names its VM running, and hands back its own words where it ends first.
func awaitRunning(ctx context.Context, dir string, ended <-chan struct{}) error {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	a := newAPI(filepath.Join(dir, apiSocket))
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	// Ask the hypervisor until it runs the VM, ends, or the time runs out
	for {
		// Finish once the VM runs
		if state, err := a.state(ctx); err == nil && state == "Running" {
			return nil
		}
		// Wait for the next look, and hand back a hypervisor that ends or a time that runs out
		select {
		case <-ended:
			return endedEarly(dir)
		case <-ctx.Done():
			return fmt.Errorf("the VM's hypervisor is yet to run the VM: %w", ctx.Err())
		case <-tick.C:
		}
	}
}

// command is the hypervisor's command line for a VM: its disk, its data disk with discard, known to the guest by its
// serial, and a read-only seed, vsock as its one device to the host, a balloon through which the guest reports the
// memory it frees so the host takes it back, and its sockets and logs in the VM's folder.
func command(dir, firmware string, m Machine) []string {
	return []string{
		"--api-socket", "path=" + filepath.Join(dir, apiSocket),
		"--cpus", "boot=" + strconv.Itoa(m.CPUs),
		"--memory", "size=" + strconv.FormatInt(m.Memory>>20, 10) + "M",
		"--firmware", firmware,
		"--disk",
		"path=" + filepath.Join(dir, diskFile) + ",image_type=raw",
		"path=" + filepath.Join(dir, dataFile) + ",image_type=raw,sparse=on,serial=" + dataSerial + ",id=data",
		"path=" + filepath.Join(dir, seedFile) + ",image_type=raw,readonly=on",
		"--vsock", "cid=" + strconv.Itoa(guestCID) + ",socket=" + filepath.Join(dir, vsockSocket),
		"--balloon", "size=0,free_page_reporting=on",
		"--serial", "file=" + filepath.Join(dir, serialLog),
		"--console", "off",
		"--log-file", filepath.Join(dir, chLog),
	}
}

// Status reads the VM's state: Absent before it is created, Running while its hypervisor runs it, and Stopped
// otherwise.
func (CloudHypervisor) Status(ctx context.Context, name string) (string, error) {
	dir := vmDir(name)
	_, err := os.Stat(filepath.Join(dir, diskFile))
	// Name a VM yet to be created
	if errors.Is(err, fs.ErrNotExist) {
		return StatusAbsent, nil
	}
	// Hand back a disk whose presence stays unknown
	if err != nil {
		return "", err
	}
	pid, err := readPID(dir)
	// Hand back a record that fails to read
	if err != nil {
		return "", err
	}
	// Name a VM whose hypervisor is gone
	if pid == 0 {
		return StatusStopped, nil
	}
	state, err := newAPI(filepath.Join(dir, apiSocket)).state(ctx)
	// Hand back a hypervisor that runs and fails to answer
	if err != nil {
		return "", fmt.Errorf("the VM's hypervisor runs and fails to answer: %w", err)
	}
	// Name the VM running where its hypervisor says so
	if state == "Running" {
		return StatusRunning, nil
	}
	return StatusStopped, nil
}

// running reports whether a process is the hypervisor of the VM in a folder, known by the API socket its command line
// names, so a process that took the number of one that is gone reads as gone.
func running(pid int, dir string) bool {
	cmdline, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	return err == nil && bytes.Contains(cmdline, []byte("path="+filepath.Join(dir, apiSocket)+"\x00"))
}

// Stop asks the VM to power off and waits for its hypervisor to end, then ends the hypervisor, each step harder than
// the last, and removes its record and sockets. A VM that is stopped already stays as it is.
func (c CloudHypervisor) Stop(ctx context.Context, name string) error {
	dir := vmDir(name)
	pid, err := readPID(dir)
	// Hand back a record that fails to read
	if err != nil {
		return err
	}
	a := newAPI(filepath.Join(dir, apiSocket))
	// Hand back a hypervisor that outlasts every step
	if err := end(ctx, pid, dir, []step{
		{func() { _ = a.powerButton(ctx) }, orDefault(c.grace, defaultGrace)},
		{func() { _ = a.shutdown(ctx) }, orDefault(c.settle, defaultSettle)},
		{func() { _ = unix.Kill(pid, unix.SIGTERM) }, orDefault(c.settle, defaultSettle)},
		{func() { _ = unix.Kill(pid, unix.SIGKILL) }, orDefault(c.settle, defaultSettle)},
	}); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, pidFile))
	removeSockets(dir)
	return nil
}

// removeSockets removes the sockets a hypervisor leaves behind in the VM's folder.
func removeSockets(dir string) {
	_ = os.Remove(filepath.Join(dir, apiSocket))
	_ = os.Remove(filepath.Join(dir, vsockSocket))
}

// Delete stops the VM and removes its folder with everything in it.
func (c CloudHypervisor) Delete(ctx context.Context, name string) error {
	// Hand back a VM that keeps running
	if err := c.Stop(ctx, name); err != nil {
		return err
	}
	return os.RemoveAll(vmDir(name))
}

// hypervisor hands back the pinned hypervisor and its firmware for this machine's architecture, downloaded once into
// the data folder.
func hypervisor(ctx context.Context) (string, string, error) {
	binary, firmware, err := hypervisorPins(Versions(), runtime.GOARCH)
	// Hand back an architecture the pins lack
	if err != nil {
		return "", "", err
	}
	binaryPath, err := pinned(ctx, binary.url, binary.sum, 0o700)
	// Hand back a hypervisor out of reach
	if err != nil {
		return "", "", err
	}
	firmwarePath, err := pinned(ctx, firmware.url, firmware.sum, 0o600)
	return binaryPath, firmwarePath, err
}

// hypervisorPins picks the hypervisor and the firmware the pins name for an architecture.
func hypervisorPins(pins map[string]string, arch string) (pin, pin, error) {
	var picked [2]pin
	// Take the hypervisor and then its firmware, each by its name and the architecture
	for i, name := range []string{"CLOUD_HYPERVISOR", "CLOUD_HYPERVISOR_FIRMWARE"} {
		key := name + "_" + strings.ToUpper(arch)
		url, ok := pins[key]
		// Turn away an architecture the pins lack
		if !ok {
			return pin{}, pin{}, fmt.Errorf("%w: %s for %s", errUnpinned, key, arch)
		}
		picked[i] = pin{url: url, sum: pins[key+"_SHA256"]}
	}
	return picked[0], picked[1], nil
}

// pinned hands back a pinned download in the data folder, below the release it comes from, fetching it the first
// time.
func pinned(ctx context.Context, url, sum string, mode os.FileMode) (string, error) {
	dir := filepath.Join(paths.Data(), "cloud-hypervisor", path.Base(path.Dir(url)))
	file := filepath.Join(dir, path.Base(url))
	// Take the download fetched before
	if _, err := os.Stat(file); err == nil {
		return file, nil
	}
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp := file + ".part"
	// Hand back a download that fails or differs from its pin
	if err := fetch.File(ctx, url, sum, tmp); err != nil {
		return "", err
	}
	// Hand back a file whose mode stays unset
	if err := os.Chmod(tmp, mode); err != nil {
		return "", err
	}
	return file, os.Rename(tmp, file)
}
