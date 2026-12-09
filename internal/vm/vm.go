// Package vm runs the VM an o3s home lives in, with the engine each host system runs natively.
package vm

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/size"
)

// template describes the machine every home's VM boots from, its pinned releases marked for versions.env to fill.
//
//go:embed o3s.yaml
var template []byte

// Engines are the VM types o3s boots a home's VM with.
var Engines = []string{"qemu", "vz", "hcs"}

// ErrNoLima asks for the VM manager a home's VM runs with.
var ErrNoLima = errors.New("o3s runs a home's VM with Lima, put limactl on PATH (https://lima-vm.io/docs/installation/)")

// Lima runs the homes' VMs, kept apart from any VMs the user runs, its own log records going to a log of their own.
type Lima struct {
	path   string
	engine string
	log    io.Writer
}

// vmDir is the folder that holds a VM's disk, seed, sockets and logs, Lima's instance folder for a VM Lima runs.
func vmDir(name string) string {
	return filepath.Join(paths.VMs(), name)
}

// Logs lists every log the VM's folder holds, such as Lima's host agent and serial console logs, by their paths.
func Logs(name string) ([]string, error) {
	return filepath.Glob(filepath.Join(vmDir(name), "*.log"))
}

// LoggingTo hands back the manager writing its log records to w, which keeps them out of what the user reads.
func (l Lima) LoggingTo(w io.Writer) Lima {
	l.log = w
	return l
}

// Manager picks the engine for this host, or the one the user names, and the VM manager o3s installed or one on PATH.
func Manager() (Lima, error) {
	engine, err := Engine()
	// Hand back why the engine is turned away
	if err != nil {
		return Lima{}, err
	}
	name := "limactl"
	// Name the binary the way Windows finds a program
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	installed := filepath.Join(paths.Lima(), "bin", name)
	// Take the copy o3s installed
	if _, err := os.Stat(installed); err == nil {
		return Lima{path: installed, engine: engine}, nil
	}
	path, err := exec.LookPath("limactl")
	// Point at the manager's installation for a host that needs it
	if err != nil {
		return Lima{}, ErrNoLima
	}
	return Lima{path: path, engine: engine}, nil
}

// Engine is the VM type this host system runs natively, or the one the user names.
func Engine() (string, error) {
	// Take the engine the user names
	if engine := os.Getenv("O3S_ENGINE"); engine != "" {
		// Turn away an engine outside the ones o3s boots
		if !slices.Contains(Engines, engine) {
			return "", fmt.Errorf("O3S_ENGINE=%s, where o3s boots a VM with %s", engine, strings.Join(Engines, ", "))
		}
		return engine, nil
	}
	// Take the engine the host system runs natively
	switch runtime.GOOS {
	case "darwin":
		return "vz", nil
	case "windows":
		return "hcs", nil
	default:
		return "qemu", nil
	}
}

// firstStart is how long a home's VM may take to boot the first time, its setup included, longer than the VM
// manager's default, which fits a VM that boots with its setup done.
const firstStart = 30 * time.Minute

// Start boots a home's VM, created from the template on its first start, with its progress on out. The VM takes the
// processors and memory the home sets and Lima's own defaults for the rest, and a VM that rests at another size than
// the home sets takes that size as it starts.
func (l Lima) Start(ctx context.Context, name string, set size.Settings, out io.Writer) error {
	names, err := l.output(ctx, "list", "--quiet")
	// Hand back a manager that fails to list its VMs
	if err != nil {
		return err
	}
	// Start the VM the home already has, resized while it rests
	if slices.Contains(strings.Fields(names), name) {
		resize, err := l.resize(ctx, name, set)
		// Hand back a VM whose size stays unknown
		if err != nil {
			return err
		}
		return l.run(ctx, nil, out, out, append(append([]string{"start"}, resize...), name)...)
	}
	args := append([]string{"start", "--name=" + name, "--vm-type=" + l.engine, "--timeout=" + firstStart.String()}, sized(set)...)
	// Name a DNS server for the engine that needs one set
	if l.engine == "hcs" {
		args = append(args, "--dns=8.8.8.8")
	}
	machine, err := Template()
	// Hand back a template whose pinned releases fail to fill
	if err != nil {
		return err
	}
	return l.run(ctx, bytes.NewReader(machine), out, out, append(args, "-")...)
}

// sized is the manager's flags for the processors and memory a home sets, the memory in GiB as the manager reads it.
func sized(set size.Settings) []string {
	var flags []string
	// Name the processors the home sets
	if set.CPUs > 0 {
		flags = append(flags, "--cpus="+strconv.Itoa(set.CPUs))
	}
	// Name the memory the home sets
	if set.Memory > 0 {
		flags = append(flags, "--memory="+strconv.FormatFloat(float64(set.Memory)/(1<<30), 'f', -1, 64))
	}
	return flags
}

// resize hands back the flags that give a resting VM the size the home sets, and none for a VM that runs, has that
// size already, or keeps Lima's defaults.
func (l Lima) resize(ctx context.Context, name string, set size.Settings) ([]string, error) {
	// Leave a VM at Lima's defaults where the home sets no size
	if set == (size.Settings{}) {
		return nil, nil
	}
	current, err := l.output(ctx, "list", "--format={{.Status}} {{.CPUs}} {{.Memory}}", name)
	// Hand back a VM whose size stays unknown
	if err != nil {
		return nil, err
	}
	var status string
	var cpus int
	var memory int64
	// Hand back an answer in another shape
	if _, err := fmt.Sscan(current, &status, &cpus, &memory); err != nil {
		return nil, fmt.Errorf("read the size of the VM %s from %q: %w", name, current, err)
	}
	// Leave a running VM as it is
	if status != "Stopped" {
		return nil, nil
	}
	// Leave out the processors the VM has already
	if set.CPUs == cpus {
		set.CPUs = 0
	}
	// Leave out the memory the VM has already, comparing whole MiB since the manager keeps memory set in GiB at a
	// float's precision
	if mebibytes(set.Memory) == mebibytes(memory) {
		set.Memory = 0
	}
	return sized(set), nil
}

// mebibytes rounds a size in bytes to whole MiB.
func mebibytes(b int64) int64 { return (b + 1<<19) >> 20 }

// Stop stops a home's VM.
func (l Lima) Stop(ctx context.Context, name string, out io.Writer) error {
	return l.run(ctx, nil, out, out, "stop", name)
}

// Exec runs a command in a home's VM, with the given streams, and hands back the command's failure.
func (l Lima) Exec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error {
	return l.run(ctx, in, out, errOut, append([]string{"shell", name}, args...)...)
}

// Status reads the state of a home's VM as the VM manager names it, such as Running or Stopped, and Absent where
// the home lacks one.
func (l Lima) Status(ctx context.Context, name string) (string, error) {
	names, err := l.output(ctx, "list", "--quiet")
	// Hand back a VM manager that fails to list its VMs
	if err != nil {
		return "", err
	}
	// Name a VM the home lacks
	if !slices.Contains(strings.Fields(names), name) {
		return "Absent", nil
	}
	status, err := l.output(ctx, "list", "--format={{.Status}}", name)
	return strings.TrimSpace(status), err
}

// Delete removes a home's VM and its disk, stopping it first so its files are free to go.
func (l Lima) Delete(ctx context.Context, name string, out io.Writer) error {
	status, err := l.output(ctx, "list", "--format={{.Status}}", name)
	// Hand back a VM whose state stays unknown
	if err != nil {
		return err
	}
	// Stop the VM first where it runs
	if strings.TrimSpace(status) == "Running" {
		// Hand back a VM that keeps running
		if err := l.Stop(ctx, name, out); err != nil {
			return err
		}
	}
	return l.run(ctx, nil, out, out, "delete", "--force", name)
}

// run runs the VM manager for o3s's own VMs, in its automation mode with its log records as JSON, which go to the
// manager's log while everything else on stderr reaches errOut. A failure the manager names comes back in its words.
func (l Lima) run(ctx context.Context, in io.Reader, out, errOut io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, l.path, append([]string{"--tty=false", "--log-format=json"}, args...)...) //nolint:gosec // o3s runs the limactl it found, with arguments it builds itself
	cmd.Env = append(os.Environ(), "LIMA_HOME="+paths.VMs())
	log := l.log
	// Drop the records where the manager logs nowhere
	if log == nil {
		log = io.Discard
	}
	split := &records{user: errOut, log: log}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, split
	err := cmd.Run()
	split.flush()
	// Hand back a failure in the manager's own words where it named one
	if err != nil && split.failure != "" {
		return &Error{Msg: split.failure, Err: err}
	}
	return err
}

// output runs the VM manager and hands back what it printed, with its error output in the failure.
func (l Lima) output(ctx context.Context, args ...string) (string, error) {
	var out, errOut bytes.Buffer
	// Hand back the error output along with the failure
	if err := l.run(ctx, nil, &out, &errOut, args...); err != nil {
		return "", fmt.Errorf("limactl %s: %w\n%s", strings.Join(args, " "), err, errOut.String())
	}
	return out.String(), nil
}
