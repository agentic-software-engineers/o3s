//go:build linux || darwin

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
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// The files every engine keeps in a VM's folder.
const (
	diskFile    = "disk.raw"
	dataFile    = "data.raw"
	seedFile    = "seed.img"
	machineFile = "machine.json"
	vsockSocket = "vm.vsock"
	serialLog   = "serial.log"
)

// defaultData is the size of a home's data disk where its machine names none, a sparse file that takes up only what
// the home writes.
const defaultData = 100 << 30

// dataSerial names the data disk to the guest, which finds it by this name.
const dataSerial = "o3s-data"

// imageSetting names a packed base image on this machine, which takes the place of the release's for a dev build or a
// test.
const imageSetting = "O3S_VM_IMAGE"

// The times a VM's process has for each step of its life.
const (
	// defaultGrace is how long a VM has to power off at the power button.
	defaultGrace = 3 * time.Minute
	// defaultSettle is how long each later step of a stop waits for the VM's process to end.
	defaultSettle = 10 * time.Second
	// readyTimeout is how long a starting VM has to tell the host it is up, its first boot included.
	readyTimeout = 10 * time.Minute
	// readyLineWait is how long the host waits for the line on each connection to the ready port.
	readyLineWait = 5 * time.Second
	// pollInterval is how often a wait looks at the VM's process again.
	pollInterval = 100 * time.Millisecond
)

// ErrAbsent marks a VM that is yet to be created.
var ErrAbsent = errors.New("the VM is yet to be created")

// create makes the VM's keys, its seed, its empty data disk and its disk from the base image of a release, grown to the
// machine's size, and gives a VM that already exists the machine's processors and memory for its next start. The disk
// comes last, so a VM reads as created once all of it is in place.
func create(ctx context.Context, version string, m Machine) error {
	dir := vmDir(m.Name)
	disk := filepath.Join(dir, diskFile)
	// Resize a VM that exists, which takes the new size at its next start
	if _, err := os.Stat(disk); err == nil {
		return resize(dir, m)
	}
	m.Data = cmp.Or(m.Data, defaultData)
	base, err := baseImage(ctx, version)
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
	current, err := readMachine(dir)
	// Hand back a machine that fails to read
	if err != nil {
		return err
	}
	current.CPUs, current.Memory = m.CPUs, m.Memory
	spec, err := json.Marshal(current)
	// Hand back a machine that fails to write down
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(dir, machineFile), spec, 0o600)
}

// readMachine reads the machine the VM in a folder is made with.
func readMachine(dir string) (Machine, error) {
	var m Machine
	spec, err := os.ReadFile(filepath.Join(dir, machineFile))
	// Hand back a machine that fails to read
	if err != nil {
		return m, err
	}
	// Hand back a machine that fails to parse
	if err := json.Unmarshal(spec, &m); err != nil {
		return m, fmt.Errorf("%s: %w", machineFile, err)
	}
	return m, nil
}

// prepare readies a created VM to start through a given o3s: its data disk grown to the machine's size, its SSH entry
// written, and the host listening on its ready port. It hands back the machine and the ready port's listener.
func prepare(dir, name, o3s string, v relay.VsockHost) (Machine, net.Listener, error) {
	m, err := readMachine(dir)
	// Hand back a machine that fails to read
	if err != nil {
		return m, nil, err
	}
	// Hand back a data disk that fails to grow
	if err := growDisk(filepath.Join(dir, dataFile), m.Data); err != nil {
		return m, nil, err
	}
	// Hand back an SSH entry that stays unwritten
	if err := writeSSHConfig(dir, name, o3s); err != nil {
		return m, nil, err
	}
	ready, err := v.Listen(relay.Ready)
	return m, ready, err
}

// self names an o3s to run: the one given, else this o3s by the file it is.
func self(o3s string) (string, error) {
	// Take the o3s given
	if o3s != "" {
		return o3s, nil
	}
	path, err := os.Executable()
	// Hand back an o3s that fails to find itself
	if err != nil {
		return "", err
	}
	// Name the o3s behind a link by the file it links to
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	return path, nil
}

// spawn starts a VM's process in a process group of its own, so it keeps running after the caller ends, with its
// output in the VM's folder, and records it there. Its channel closes once the process ends while this one runs.
func spawn(dir, binary string, args []string) (<-chan struct{}, error) {
	cmd, err := launch(dir, binary, args)
	// Hand back a process that fails to start
	if err != nil {
		return nil, err
	}
	ended := make(chan struct{})
	// Collect the process's exit whenever it ends while this process runs
	go func() {
		_ = cmd.Wait()
		close(ended)
	}()
	// Hand back a record that fails to write, ending the process the record alone finds again
	if err := atomicfile.Write(filepath.Join(dir, pidFile), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		_ = cmd.Process.Kill()
		return nil, err
	}
	return ended, nil
}

// launch starts a VM's process in a process group of its own with its output in the VM's folder.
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
	cmd := exec.Command(binary, args...) //nolint:noctx // the VM's process outlives the call that starts it
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd, cmd.Start()
}

// awaitReady waits for the guest's ready line on the ready port, and hands back a VM's process that ends first or a
// time that runs out.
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
	// Wait for the ready line, the process's end, or the time to run out
	select {
	case <-ready:
		return nil
	case <-ended:
		return endedEarly(dir)
	case <-ctx.Done():
		return fmt.Errorf("the VM is yet to say it is up: %w", ctx.Err())
	}
}

// endedEarly names a VM's process that ended while its VM started, in the process's own words, and removes its
// record.
func endedEarly(dir string) error {
	_ = os.Remove(filepath.Join(dir, pidFile))
	words, _ := os.ReadFile(filepath.Join(dir, stderrLog))
	return fmt.Errorf("the VM's hypervisor ended while starting: %s", bytes.TrimSpace(words))
}

// sshExec runs a command in a VM over SSH through the VM's own entry, with a terminal where the caller's input is one,
// and hands back the command's failure.
func sshExec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error {
	f, isFile := in.(*os.File)
	cmd := exec.CommandContext(ctx, "ssh", sshArgs(vmDir(name), name, isFile && term.IsTerminal(f.Fd()), args)...) //nolint:gosec // o3s runs the system's SSH with arguments it builds itself
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
	return cmd.Run()
}

// readPID reads the VM's process from its record, and zero where the record is missing or names a process that is
// gone, which removes the record.
func readPID(dir string) (int, error) {
	record := filepath.Join(dir, pidFile)
	b, err := os.ReadFile(record)
	// Read a missing record as a process that is gone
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

// step is one way to end a VM's process, and how long the process has to end after it.
type step struct {
	act  func()
	wait time.Duration
}

// end takes each step while the VM's process runs, a step the process refuses leading on to the next, and hands back
// a process that outlasts every step.
func end(ctx context.Context, pid int, dir string, steps []step) error {
	// Take each step while the process runs
	for _, s := range steps {
		// Finish once the process is gone
		if !running(pid, dir) {
			break
		}
		s.act()
		// Hand back a stop the caller called off
		if err := gone(ctx, pid, dir, s.wait); err != nil {
			return err
		}
	}
	// Hand back a process that outlasts every step
	if pid != 0 && running(pid, dir) {
		return fmt.Errorf("the VM's hypervisor %d keeps running", pid)
	}
	return nil
}

// gone waits up to a time for the VM's process to end, and hands back the caller's reason where it calls the wait off.
func gone(ctx context.Context, pid int, dir string, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	// Look again until the process ends or the time runs out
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

// baseImage hands back the raw base image a VM's disk starts from, unpacked once per image into the data folder: the
// image the environment names, else the one of the release.
func baseImage(ctx context.Context, version string) (string, error) {
	url, err := imageURL(version)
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

// imageURL names where the packed base image lives: the file the environment names, else the release's.
func imageURL(version string) (string, error) {
	// Take the image this machine holds
	if local := os.Getenv(imageSetting); local != "" {
		abs, err := filepath.Abs(local)
		return "file://" + abs, err
	}
	folder, err := release.Folder(version)
	return folder + "/" + imageName(runtime.GOARCH), err
}

// imageName names the packed base image a release publishes for an architecture.
func imageName(arch string) string {
	return "o3s-vm-" + arch + ".raw.zst"
}
