//go:build linux || darwin

package vm

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// The files of a VM whose engine runs in a process of its own, in the VM's folder.
const (
	diskFile    = "disk.raw"
	dataFile    = "data.raw"
	seedFile    = "seed.img"
	vsockSocket = "vm.vsock"
)

// dataSerial names the data disk to the guest, which finds it by this name.
const dataSerial = "o3s-data"

// create makes the VM's keys, its seed, its empty data disk and its disk from the base image of the running release,
// grown to the machine's size, and gives a VM that already exists the machine's processors and memory for its next
// start. The disk comes last, so a VM reads as created once all of it is in place.
func create(ctx context.Context, m Machine) error {
	dir := vmDir(m.Name)
	disk := filepath.Join(dir, diskFile)
	// Resize a VM that exists, which takes the new size at its next start
	if _, err := os.Stat(disk); err == nil {
		return resize(dir, m)
	}
	m.Data = cmp.Or(m.Data, defaultData)
	base, sum, err := baseImage(ctx)
	// Hand back a base image out of reach
	if err != nil {
		return err
	}
	m.Image = sum
	// Hand back a folder, machine, keys or seed that fail to appear
	if err := newFolder(dir, m, seedFile); err != nil {
		return err
	}
	// Hand back a data disk that fails to appear
	if err := newDataDisk(filepath.Join(dir, dataFile), m.Data); err != nil {
		return err
	}
	return cloneDisk(base, disk, m.Disk)
}

// stage makes a root disk from the running release's base image beside the one the VM boots, grown to the machine's
// size, and reports whether a new image waits.
func stage(ctx context.Context, name string) (bool, error) {
	dir := vmDir(name)
	m, err := readMachine(dir)
	// Turn away a VM yet to be created
	if errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("%w: %s", ErrAbsent, name)
	}
	// Hand back a machine that fails to read
	if err != nil {
		return false, err
	}
	base, sum, err := baseImage(ctx)
	// Hand back a base image out of reach
	if err != nil {
		return false, err
	}
	return stageRoot(dir, rootsIn(dir, diskFile), filepath.Join(dir, dataFile), sum, func(path string) error {
		return cloneDisk(base, path, m.Disk)
	})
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

// endedEarly names a VM's process that ended while its VM started, in the process's own words, and removes its
// record.
func endedEarly(dir string) error {
	_ = os.Remove(filepath.Join(dir, pidFile))
	words, _ := os.ReadFile(filepath.Join(dir, stderrLog))
	return fmt.Errorf("the VM's hypervisor ended while starting: %s", bytes.TrimSpace(words))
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

// baseImage hands back the raw base image a VM's disk starts from, unpacked once per image into the data folder, and
// its checksum: the image the environment names, else the one of the running release.
func baseImage(ctx context.Context) (string, string, error) {
	url, err := imageURL()
	// Hand back an image that stays unnamed
	if err != nil {
		return "", "", err
	}
	sum, err := fetch.Checksum(ctx, url+".sha256")
	// Hand back an image whose checksum is out of reach
	if err != nil {
		return "", "", err
	}
	dir := filepath.Join(paths.Data(), "images", sum)
	raw := filepath.Join(dir, "base.raw")
	// Take the image unpacked before
	if _, err := os.Stat(raw); err == nil {
		return raw, sum, nil
	}
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	packed := raw + ".zst"
	defer os.Remove(packed)
	// Hand back an image that fails to download
	if err := fetch.File(ctx, url, sum, packed); err != nil {
		return "", "", err
	}
	return raw, sum, unpack(packed, raw)
}
