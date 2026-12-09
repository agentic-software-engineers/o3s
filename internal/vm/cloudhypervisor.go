//go:build linux

package vm

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// The files in a VM's folder.
const (
	diskFile    = "disk.raw"
	dataFile    = "data.raw"
	seedFile    = "seed.img"
	machineFile = "machine.json"
	pidFile     = "ch.pid"
	apiSocket   = "ch.sock"
	vsockSocket = "vm.vsock"
	serialLog   = "serial.log"
	chLog       = "ch.log"
	stdoutLog   = "ch.stdout.log"
	stderrLog   = "ch.stderr.log"
)

// defaultData is the size of a home's data disk where its machine names none, a sparse file that takes up only what
// the home writes.
const defaultData = 100 << 30

// dataSerial names the data disk to the guest, which finds it by this name.
const dataSerial = "o3s-data"

// guestCID is the vsock address the VM takes, the first one a guest may hold.
const guestCID = 3

// imageSetting names a packed base image on this machine, which takes the place of the release's for a dev build or a
// test.
const imageSetting = "O3S_VM_IMAGE"

// The times a VM's hypervisor has for each step of its life.
const (
	// defaultGrace is how long a VM has to power off at the power button.
	defaultGrace = 3 * time.Minute
	// defaultSettle is how long each later step of a stop waits for the hypervisor to end.
	defaultSettle = 10 * time.Second
	// startTimeout is how long a starting hypervisor has to run its VM.
	startTimeout = 30 * time.Second
	// readyTimeout is how long a starting VM has to tell the host it is up, its first boot included.
	readyTimeout = 10 * time.Minute
	// readyLineWait is how long the host waits for the line on each connection to the ready port.
	readyLineWait = 5 * time.Second
	// pollInterval is how often a wait looks at the hypervisor again.
	pollInterval = 100 * time.Millisecond
)

var (
	// ErrNoKVM marks a Linux host whose user lacks KVM, which runs the home's VM there.
	ErrNoKVM = errors.New("this machine's user lacks read and write access to /dev/kvm, which runs the home's VM on Linux")
	// ErrAbsent marks a VM that is yet to be created.
	ErrAbsent = errors.New("the VM is yet to be created")
	// errUnpinned marks an architecture versions.env pins no hypervisor or firmware for.
	errUnpinned = errors.New("versions.env pins no hypervisor or firmware for this architecture")
)

// pin is a download versions.env pins, where it lives and the checksum it carries.
type pin struct {
	url string
	sum string
}

// CloudHypervisor runs each home's VM in a hypervisor process of its own, which keeps running after o3s ends, with
// vsock as the VM's one device to the host.
type CloudHypervisor struct {
	// Version is the o3s release whose base image a new VM starts from.
	Version string
	// Proxy is the o3s an SSH client runs to reach the VM, this o3s where empty.
	Proxy string
	// grace is how long a VM has to power off at the power button, the default where empty.
	grace time.Duration
	// settle is how long each later step of a stop waits for the hypervisor to end, the default where empty.
	settle time.Duration
}

// Check names what this host lacks to run the VMs: KVM open to the user.
func (CloudHypervisor) Check() error {
	// Name KVM where the user lacks it
	if unix.Access("/dev/kvm", unix.R_OK|unix.W_OK) != nil {
		return ErrNoKVM
	}
	return nil
}

// Vsock is the host side of the VM's vsock device, in the VM's folder.
func (CloudHypervisor) Vsock(name string) relay.VsockHost {
	return relay.VsockHost{Socket: filepath.Join(vmDir(name), vsockSocket)}
}

// Create makes the VM's keys, its seed, its empty data disk and its disk from the base image, grown to the machine's
// size, and gives a VM that already exists the machine's processors and memory for its next start. The disk comes last,
// so a VM reads as created once all of it is in place.
func (c CloudHypervisor) Create(ctx context.Context, m Machine) error {
	dir := vmDir(m.Name)
	disk := filepath.Join(dir, diskFile)
	// Resize a VM that exists, which takes the new size at its next start
	if _, err := os.Stat(disk); err == nil {
		return resize(dir, m)
	}
	m.Data = cmp.Or(m.Data, defaultData)
	base, err := c.base(ctx)
	// Hand back a base image out of reach
	if err != nil {
		return err
	}
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	spec, err := json.Marshal(m)
	// Hand back a machine that fails to write down
	if err != nil {
		return err
	}
	// Hand back a machine that fails to keep
	if err := atomicfile.Write(filepath.Join(dir, machineFile), spec, 0o600); err != nil {
		return err
	}
	keys, err := newSSHKeys()
	// Hand back keys that fail to appear
	if err != nil {
		return err
	}
	// Hand back keys that fail to keep
	if err := writeSSHKeys(dir, m.Name, keys); err != nil {
		return err
	}
	// Hand back a seed that fails to write
	if err := writeSeed(filepath.Join(dir, seedFile), m, keys); err != nil {
		return err
	}
	// Hand back a data disk that fails to appear
	if err := newDataDisk(filepath.Join(dir, dataFile), m.Data); err != nil {
		return err
	}
	return cloneDisk(base, disk, m.Disk)
}

// resize records a machine's processors and memory for the VM in a folder, keeping the sizes of the disks it has.
func resize(dir string, m Machine) error {
	var current Machine
	path := filepath.Join(dir, machineFile)
	spec, err := os.ReadFile(path)
	// Hand back a machine that fails to read
	if err != nil {
		return err
	}
	// Hand back a machine that fails to parse
	if err := json.Unmarshal(spec, &current); err != nil {
		return fmt.Errorf("%s: %w", machineFile, err)
	}
	current.CPUs, current.Memory = m.CPUs, m.Memory
	spec, err = json.Marshal(current)
	// Hand back a machine that fails to write down
	if err != nil {
		return err
	}
	return atomicfile.Write(path, spec, 0o600)
}

// Start grows the VM's data disk to the machine's size, boots the VM in a hypervisor of its own, which keeps running
// after the caller ends, and waits until the guest says it is up. A VM that runs already stays as it is.
func (c CloudHypervisor) Start(ctx context.Context, name string) error {
	status, err := c.Status(ctx, name)
	// Hand back a VM whose state stays unknown
	if err != nil {
		return err
	}
	// Leave a running VM as it is, and turn away one yet to be created
	switch status {
	case "Running":
		return nil
	case "Absent":
		return fmt.Errorf("%w: %s", ErrAbsent, name)
	}
	dir := vmDir(name)
	var m Machine
	spec, err := os.ReadFile(filepath.Join(dir, machineFile))
	// Hand back a machine that fails to read
	if err != nil {
		return err
	}
	// Hand back a machine that fails to parse
	if err := json.Unmarshal(spec, &m); err != nil {
		return fmt.Errorf("%s: %w", machineFile, err)
	}
	// Hand back a data disk that fails to grow
	if err := growDisk(filepath.Join(dir, dataFile), m.Data); err != nil {
		return err
	}
	binary, firmware, err := hypervisor(ctx)
	// Hand back a hypervisor out of reach
	if err != nil {
		return err
	}
	proxy, err := c.proxy()
	// Hand back an o3s that fails to find itself
	if err != nil {
		return err
	}
	// Hand back an SSH entry that stays unwritten
	if err := writeSSHConfig(dir, name, proxy); err != nil {
		return err
	}
	removeSockets(dir)
	ready, err := c.Vsock(name).Listen(relay.Ready)
	// Hand back a ready port that fails to listen
	if err != nil {
		return err
	}
	defer ready.Close()
	cmd, err := launch(dir, binary, command(dir, firmware, m))
	// Hand back a hypervisor that fails to start
	if err != nil {
		return err
	}
	ended := make(chan struct{})
	// Collect the hypervisor's exit whenever it ends while this process runs
	go func() {
		_ = cmd.Wait()
		close(ended)
	}()
	// Hand back a record that fails to write, ending the hypervisor the record alone finds again
	if err := atomicfile.Write(filepath.Join(dir, pidFile), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		_ = cmd.Process.Kill()
		return err
	}
	// Hand back a hypervisor that fails to run the VM
	if err := awaitRunning(ctx, dir, ended); err != nil {
		return err
	}
	return awaitReady(ctx, ready, ended, dir, readyTimeout)
}

// proxy names the o3s an SSH client runs to reach the VM: the one the driver names, else this o3s by the file it is.
func (c CloudHypervisor) proxy() (string, error) {
	// Take the o3s the driver names
	if c.Proxy != "" {
		return c.Proxy, nil
	}
	self, err := os.Executable()
	// Hand back an o3s that fails to find itself
	if err != nil {
		return "", err
	}
	// Name the o3s behind a link by the file it links to
	if target, err := filepath.EvalSymlinks(self); err == nil {
		self = target
	}
	return self, nil
}

// awaitReady waits for the guest's ready line on the ready port, and hands back a hypervisor that ends first or a time
// that runs out.
func awaitReady(ctx context.Context, l net.Listener, ended <-chan struct{}, dir string, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	ready := make(chan struct{})
	// Read each connection's line until the ready line arrives or the listener closes
	go func() {
		for {
			c, err := l.Accept()
			// End once the listener closes
			if err != nil {
				return
			}
			_ = c.SetReadDeadline(time.Now().Add(readyLineWait))
			line, _ := bufio.NewReader(io.LimitReader(c, 64)).ReadString('\n')
			_ = c.Close()
			// Finish at the ready line
			if strings.TrimSpace(line) == "ready" {
				close(ready)
				return
			}
		}
	}()
	// Wait for the ready line, the hypervisor's end, or the time to run out
	select {
	case <-ready:
		return nil
	case <-ended:
		return endedEarly(dir)
	case <-ctx.Done():
		return fmt.Errorf("the VM is yet to say it is up: %w", ctx.Err())
	}
}

// endedEarly names a hypervisor that ended while its VM started, in the hypervisor's own words, and removes its record.
func endedEarly(dir string) error {
	_ = os.Remove(filepath.Join(dir, pidFile))
	words, _ := os.ReadFile(filepath.Join(dir, stderrLog))
	return fmt.Errorf("the VM's hypervisor ended while starting: %s", bytes.TrimSpace(words))
}

// Exec runs a command in the VM over SSH through the VM's own entry, with a terminal where the caller's input is one,
// and hands back the command's failure.
func (CloudHypervisor) Exec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error {
	f, isFile := in.(*os.File)
	cmd := exec.CommandContext(ctx, "ssh", sshArgs(vmDir(name), name, isFile && term.IsTerminal(f.Fd()), args)...) //nolint:gosec // o3s runs the system's SSH with arguments it builds itself
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
	return cmd.Run()
}

// launch starts the hypervisor in a process group of its own, so it keeps running after the caller ends, with its
// output in the VM's folder.
func launch(dir, binary string, args []string) (*exec.Cmd, error) {
	stdout, err := os.Create(filepath.Join(dir, stdoutLog))
	// Hand back a log that fails to open
	if err != nil {
		return nil, err
	}
	defer stdout.Close()
	stderr, err := os.Create(filepath.Join(dir, stderrLog))
	// Hand back a log that fails to open
	if err != nil {
		return nil, err
	}
	defer stderr.Close()
	cmd := exec.Command(binary, args...) //nolint:noctx // the hypervisor outlives the call that starts it
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd, cmd.Start()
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
		return "Absent", nil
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
		return "Stopped", nil
	}
	state, err := newAPI(filepath.Join(dir, apiSocket)).state(ctx)
	// Hand back a hypervisor that runs and fails to answer
	if err != nil {
		return "", fmt.Errorf("the VM's hypervisor runs and fails to answer: %w", err)
	}
	// Name the VM running where its hypervisor says so
	if state == "Running" {
		return "Running", nil
	}
	return "Stopped", nil
}

// readPID reads the process of the VM's hypervisor from its record, and zero where the record is missing or names a
// process that is gone, which removes the record.
func readPID(dir string) (int, error) {
	record := filepath.Join(dir, pidFile)
	b, err := os.ReadFile(record)
	// Read a missing record as a hypervisor that is gone
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	// Hand back a record that fails to read
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	// Hand back a record that fails to parse
	if err != nil {
		return 0, fmt.Errorf("%s: %w", record, err)
	}
	// Remove a record whose process is gone
	if !running(pid, dir) {
		_ = os.Remove(record)
		return 0, nil
	}
	return pid, nil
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
	steps := []struct {
		act  func()
		wait time.Duration
	}{
		{func() { _ = a.powerButton(ctx) }, orDefault(c.grace, defaultGrace)},
		{func() { _ = a.shutdown(ctx) }, orDefault(c.settle, defaultSettle)},
		{func() { _ = unix.Kill(pid, unix.SIGTERM) }, orDefault(c.settle, defaultSettle)},
		{func() { _ = unix.Kill(pid, unix.SIGKILL) }, orDefault(c.settle, defaultSettle)},
	}
	// Take each step while the hypervisor runs, a step the hypervisor refuses leading on to the next
	for _, step := range steps {
		// Finish once the hypervisor is gone
		if !running(pid, dir) {
			break
		}
		step.act()
		// Hand back a stop the caller called off
		if err := gone(ctx, pid, dir, step.wait); err != nil {
			return err
		}
	}
	// Hand back a hypervisor that outlasts every step
	if pid != 0 && running(pid, dir) {
		return fmt.Errorf("the VM's hypervisor %d keeps running", pid)
	}
	_ = os.Remove(filepath.Join(dir, pidFile))
	removeSockets(dir)
	return nil
}

// gone waits up to a time for the hypervisor to end, and hands back the caller's reason where it calls the wait off.
func gone(ctx context.Context, pid int, dir string, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	// Look again until the hypervisor ends or the time runs out
	for running(pid, dir) && time.Now().Before(deadline) {
		// Wait for the next look, and hand back a wait the caller calls off
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
	return nil
}

// orDefault hands back a time, or the default where it is empty.
func orDefault(d, fallback time.Duration) time.Duration {
	// Fall back where the time is empty
	if d <= 0 {
		return fallback
	}
	return d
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

// base hands back the raw base image a VM's disk starts from, unpacked once per image into the data folder: the image
// the environment names, else the one of the running release.
func (c CloudHypervisor) base(ctx context.Context) (string, error) {
	url, err := c.imageURL()
	// Hand back an image that stays unnamed
	if err != nil {
		return "", err
	}
	sum, err := fetch.Checksum(ctx, url+".sha256")
	// Hand back an image whose checksum is out of reach
	if err != nil {
		return "", err
	}
	dir := filepath.Join(paths.Data(), "images", sum)
	raw := filepath.Join(dir, "base.raw")
	// Take the image unpacked before
	if _, err := os.Stat(raw); err == nil {
		return raw, nil
	}
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	packed := raw + ".zst"
	defer os.Remove(packed)
	// Hand back an image that fails to download
	if err := fetch.File(ctx, url, sum, packed); err != nil {
		return "", err
	}
	return raw, unpack(packed, raw)
}

// imageURL names where the packed base image lives: the file the environment names, else the running release's.
func (c CloudHypervisor) imageURL() (string, error) {
	// Take the image this machine holds
	if local := os.Getenv(imageSetting); local != "" {
		abs, err := filepath.Abs(local)
		return "file://" + abs, err
	}
	folder, err := release.Folder(c.Version)
	return folder + "/" + imageName(runtime.GOARCH), err
}

// imageName names the packed base image a release publishes for an architecture.
func imageName(arch string) string {
	return "o3s-vm-" + arch + ".raw.zst"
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
