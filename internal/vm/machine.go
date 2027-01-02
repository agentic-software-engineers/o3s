//go:build linux || darwin || windows || js

package vm

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// The files every engine keeps in a VM's folder.
const (
	machineFile = "machine.json"
	serialLog   = "serial.log"
)

// defaultData is the size of a home's data disk where its machine names none, a disk that takes up only what the home
// writes.
const defaultData = 100 << 30

// imageSetting names a packed base image on this machine, which takes the place of the release's for a dev build or a
// test.
const imageSetting = "O3S_VM_IMAGE"

// The times a VM has for each step of its life.
const (
	// defaultGrace is how long a VM has to power off once asked.
	defaultGrace = 3 * time.Minute
	// defaultSettle is how long each later step of a stop waits for the VM to end.
	defaultSettle = 10 * time.Second
	// slowestBoot is the slowest healthy first boot measured from start to ready, on GitHub's macOS Intel runners, whose
	// slow clock stretches every boot; a boot into a swapped root counts as a first boot.
	slowestBoot = 6*time.Minute + 36*time.Second
	// readyTimeout is how long a starting VM has to tell the host it is up, its first boot included: half again the
	// slowest boot measured, rounded up to the minute, so a slow but healthy boot gets ready within it.
	readyTimeout = (slowestBoot*3/2 + time.Minute - 1) / time.Minute * time.Minute
	// readyLineWait is how long the host waits for the line on each connection to the ready port.
	readyLineWait = 5 * time.Second
	// pollInterval is how often a wait looks at the VM again.
	pollInterval = 100 * time.Millisecond
)

// ErrAbsent marks a VM that is yet to be created.
var ErrAbsent = errors.New("the VM is yet to be created")

// newFolder makes a new VM's folder with its machine, its keys and its seed, the seed under the name its engine reads.
func newFolder(dir string, m Machine, seed string) error {
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Hand back a machine that fails to keep
	if err := writeMachine(dir, m); err != nil {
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
	return writeSeed(filepath.Join(dir, seed), m, keys)
}

// writeMachine keeps the machine the VM in a folder is made with.
func writeMachine(dir string, m Machine) error {
	spec, err := json.Marshal(m)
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

// resize records a machine's processors and memory for the VM in a folder, keeping the sizes of the disks it has.
func resize(dir string, m Machine) error {
	current, err := readMachine(dir)
	// Hand back a machine that fails to read
	if err != nil {
		return err
	}
	current.CPUs, current.Memory = m.CPUs, m.Memory
	return writeMachine(dir, current)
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

// awaitReady waits for the guest's ready line on the ready port, and hands back the reason of a VM that ends first or
// a wait that runs out, each marked as a guest that failed to come up.
func awaitReady(caller context.Context, l net.Listener, ended <-chan struct{}, reason func() error, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(caller, wait)
	defer cancel()
	ready := make(chan struct{})
	// Read each connection's line until the ready line arrives or the listener closes
	go func() {
		// Take every connection until the ready line arrives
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
	// Wait for the ready line, the VM's end, or the time to run out
	select {
	case <-ready:
		return nil
	case <-ended:
		return notUp{error: reason()}
	case <-ctx.Done():
		err := fmt.Errorf("the VM is yet to say it is up: %w", ctx.Err())
		// Leave a start the caller ended unjudged, and name a guest silent for the whole wait as one that failed to come up
		if caller.Err() != nil {
			return err
		}
		return notUp{error: err, slow: true}
	}
}

// notUp marks a guest that failed to come up: its VM ended before it said it was up, or it stayed silent for the
// whole wait. A start that fails for any other reason leaves the guest unjudged.
type notUp struct {
	error
	// slow tells a guest still silent at the wait's end, which may yet come up on another try, from a VM that ended.
	slow bool
}

// Unwrap hands back the failure the guest gave.
func (n notUp) Unwrap() error {
	return n.error
}

// sshExec runs a command in a VM over SSH through the VM's own entry, with a terminal where the caller's input is one,
// and hands back the command's failure.
func sshExec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error {
	f, isFile := in.(*os.File)
	cmd := exec.CommandContext(ctx, "ssh", sshArgs(vmDir(name), name, isFile && term.IsTerminal(f.Fd()), args)...) //nolint:gosec // o3s runs the system's SSH with arguments it builds itself
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
	return cmd.Run()
}

// orDefault hands back a time, or the default where it is empty.
func orDefault(d, fallback time.Duration) time.Duration {
	// Fall back where the time is empty
	if d <= 0 {
		return fallback
	}
	return d
}

// imageURL names where the packed base image lives: the file the environment names, else the running release's.
func imageURL() (string, error) {
	// Take the image this machine holds
	if local := os.Getenv(imageSetting); local != "" {
		abs, err := filepath.Abs(local)
		return fetch.FileURL(abs), err
	}
	folder, err := release.Folder(release.Running())
	return folder + "/" + release.Current().ImageAsset(), err
}

// replace writes a file beside its place with the function given and moves it into place once the function succeeds.
func replace(path string, write func(*os.File) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	// Hand back a folder that refuses a new file
	if err != nil {
		return err
	}
	// Clean up the temporary file whenever it stays behind
	defer os.Remove(tmp.Name())
	// Hand back a write that fails
	if err := write(tmp); err != nil {
		return errors.Join(err, tmp.Close())
	}
	// Hand back a file that fails to close
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
