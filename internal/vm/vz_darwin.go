package vm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/agentic-software-engineers/o3s/internal/clock"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/rotate"
)

// The files of the VM's process in a VM's folder.
const (
	pidFile   = "vz.pid"
	efiFile   = "vz.efi"
	idFile    = "vz.id"
	stdoutLog = "vz.stdout.log"
	stderrLog = "vz.stderr.log"
	// trailLog notes each step of the VM's life, every start of the VM in turn, each line with its time.
	trailLog = "vz.trail.log"
	// lastSerialLog keeps the console of the VM's boot before the current one.
	lastSerialLog = "serial.last.log"
)

// trailLimit is the size at which the trail moves aside to one older file, which holds many starts of the VM.
const trailLimit = 1 << 20

// trailFlags stamp each line of the trail with its time in UTC, to the microsecond.
const trailFlags = log.LUTC | log.Ldate | log.Ltime | log.Lmicroseconds

// runCommand is the o3s command that runs a VM in its own process.
const runCommand = "vz-run"

// VZ runs each home's VM in Apple's Virtualization framework, in an o3s process of its own that keeps running after
// the caller ends, with vsock as the VM's one device to the host.
type VZ struct {
	// O3s is the o3s that runs the VM and that an SSH client runs to reach it, this o3s where empty. It carries the
	// virtualization entitlement.
	O3s string
	// grace is how long a VM has to power off once asked before its process stops it, the default where empty.
	grace time.Duration
	// settle is how long the VM's process has to end after the grace and once killed, the default where empty.
	settle time.Duration
	// release is how long a start waits for the framework to let go of the VM's disks, the default where empty.
	release time.Duration
}

// ErrDiskHeld names a VM's disk another process keeps locked, as the framework does while a VM runs from it.
var ErrDiskHeld = errors.New("another process keeps holding the VM's disk")

// defaultRelease is how long a start waits for the framework to let go of the VM's disks, which its own process
// holds a moment past the end of the VM's process.
const defaultRelease = 30 * time.Second

// Native is the driver this host system runs a home's VM with.
type Native = VZ

// VZ is a driver on macOS.
var _ Driver = VZ{}

// Engine names the engine homes record for this driver.
func (VZ) Engine() string { return homes.VZ }

// Needs names the Virtualization framework that runs the VMs, which every macOS o3s runs on ships with.
func (VZ) Needs() []need.Need {
	return []need.Need{{Name: "Virtualization framework", Met: true, Says: "macOS 13 or later"}}
}

// Vsock is the host side of the VM's vsock device, in the VM's folder.
func (VZ) Vsock(name string) relay.VsockHost {
	return relay.VsockHost{Socket: filepath.Join(vmDir(name), vsockSocket)}
}

// Create makes the VM's keys, its seed, its empty data disk and its disk from the base image, grown to the machine's
// size, and gives a VM that already exists the machine's processors and memory for its next start. The disk comes last,
// so a VM reads as created once all of it is in place.
func (z VZ) Create(ctx context.Context, m Machine) error {
	return create(ctx, m)
}

// Start grows the VM's data disk to the machine's size, boots the VM in an o3s process of its own, which keeps running
// after the caller ends, and waits until the guest says it is up. A VM with a staged image boots it, and boots its
// earlier image again where the new one fails to come up. A VM that runs already stays as it is.
func (z VZ) Start(ctx context.Context, name string) error {
	status, err := z.Status(ctx, name)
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
		return z.boot(ctx, name)
	}, func(ctx context.Context) error {
		return z.Stop(ctx, name)
	})
}

// NewImage reports whether the running release ships the VM a base image other than the one it boots or has staged.
func (VZ) NewImage(ctx context.Context, name string) (bool, error) {
	return newImage(ctx, name, diskFile)
}

// Waiting reads what the VM holds staged for its next start, and the urgent fix it brings.
func (VZ) Waiting(ctx context.Context, name string) (Waiting, error) {
	return waiting(ctx, name, diskFile)
}

// Staged reports when the image the VM takes at its next start was staged, the zero time where none waits.
func (VZ) Staged(_ context.Context, name string) (time.Time, error) {
	return staged(name, diskFile)
}

// Stage makes a root disk from the running release's base image beside the one the VM boots, which the VM takes at its
// next start, and reports whether a new image waits.
func (VZ) Stage(ctx context.Context, name string) (bool, error) {
	return stage(ctx, name, diskFile, dataFile, func(ctx context.Context) (string, Base, error) {
		return baseImage(ctx, currentImage)
	}, cloneDisk)
}

// boot starts a created VM's process and waits until the guest says it is up.
func (z VZ) boot(ctx context.Context, name string) error {
	o3s, err := self(z.O3s)
	// Hand back an o3s that fails to find itself
	if err != nil {
		return err
	}
	dir := vmDir(name)
	_, ready, err := prepare(dir, name, o3s, z.Vsock(name))
	// Hand back a VM that fails to get ready to start
	if err != nil {
		return err
	}
	defer ready.Close()
	// Hand back a disk a VM's process that ended without a stop left held, which the framework would turn away as an
	// invalid attachment
	if err := disksFree(ctx, newVZSpec(dir, Machine{}).Disks, orDefault(z.release, defaultRelease)); err != nil {
		return err
	}
	ended, err := spawn(dir, o3s, []string{runCommand, dir})
	// Hand back a VM's process that fails to start
	if err != nil {
		return err
	}
	return awaitReady(ctx, ready, ended, func() error { return endedEarly(dir) }, readyTimeout)
}

// disksFree waits until no process holds a lock on any of the VM's writable disks, as the framework locks each one
// while a VM runs from it and its own process lets go a moment after the VM's process ends, and hands back a disk
// still held at the wait's end.
func disksFree(ctx context.Context, disks []vzDisk, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	// Look at every writable disk in turn
	for _, d := range disks {
		// Pass over a disk the guest only reads, which the framework shares
		if d.ReadOnly {
			continue
		}
		// Look again until the disk is free or the time runs out
		for {
			free, err := diskFree(d.Path)
			// Hand back a disk that fails to open
			if err != nil {
				return err
			}
			// Go on to the next disk once this one is free
			if free {
				break
			}
			// Hand back a disk held past the wait
			if time.Now().After(deadline) {
				return fmt.Errorf("%w: %s", ErrDiskHeld, d.Path)
			}
			// Wait for the next look, and hand back a wait the caller calls off
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pollInterval):
			}
		}
	}
	return nil
}

// diskFree reports whether no process holds a lock on a disk, by taking the lock the framework takes and letting go
// of it at once.
func diskFree(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	// Count a disk yet to be made as free
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	// Hand back a disk that fails to open
	if err != nil {
		return false, err
	}
	defer f.Close()
	err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	// Read a lock another process holds as a disk in use
	if errors.Is(err, unix.EWOULDBLOCK) {
		return false, nil
	}
	// Hand back a lock that fails for another reason
	if err != nil {
		return false, err
	}
	return true, unix.Flock(int(f.Fd()), unix.LOCK_UN)
}

// Exec runs a command in the VM over SSH through the VM's own entry, with a terminal where the caller's input is one,
// and hands back the command's failure.
func (VZ) Exec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error {
	return sshExec(ctx, name, in, out, errOut, args...)
}

// Status reads the VM's state: Absent before it is created, Running while its process runs it, and Stopped otherwise.
func (VZ) Status(_ context.Context, name string) (string, error) {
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
	// Name a VM whose process is gone
	if pid == 0 {
		return StatusStopped, nil
	}
	return StatusRunning, nil
}

// procArgs reads the command line a process runs.
var procArgs = func(pid int) ([]byte, error) { return unix.SysctlRaw("kern.procargs2", pid) }

// signal sends a signal to the VM's process.
var signal = unix.Kill

// running reports whether a process is the one that runs the VM in a folder, known by the command and folder its
// command line names, so a process that took the number of one that is gone reads as gone. Where the look at the
// command line fails, the process counts as the VM while this user may signal it and the VM's disks are held, as the
// framework holds them while the VM runs: a VM keeps its record and its stop through a look the system turned away,
// and a process of another user, which this user's VM never is, or one that took the number of a VM whose disks are
// free reads as gone and is never signaled.
func running(pid int, dir string) bool {
	// Read a number that names no single process as gone
	if pid <= 0 {
		return false
	}
	args, err := procArgs(pid)
	// Know the process by its command line where the look reads it
	if err == nil {
		return bytes.Contains(args, []byte("\x00"+runCommand+"\x00"+dir+"\x00"))
	}
	return unix.Kill(pid, 0) == nil && disksHeld(dir)
}

// disksHeld reports whether a process holds the lock on any of the VM's writable disks, a disk that fails to open
// counting as free, so a VM whose disks stay unknown is never taken for a process that runs.
func disksHeld(dir string) bool {
	// Look at every disk the VM writes to
	for _, d := range newVZSpec(dir, Machine{}).Disks {
		// Count a writable disk another process locks as held
		if free, err := diskFree(d.Path); !d.ReadOnly && err == nil && !free {
			return true
		}
	}
	return false
}

// Stop asks the VM's process to power the guest off, which stops the VM through the framework at the grace's end, and
// waits for the process to end, then kills a process that outlasts that, removes its record and sockets, and waits for
// the framework to let go of the VM's disks. A VM that is stopped already stays as it is.
func (z VZ) Stop(ctx context.Context, name string) error {
	dir := vmDir(name)
	pid, err := readPID(dir)
	// Hand back a record that fails to read
	if err != nil {
		return err
	}
	// Hand back a process that outlasts every step
	if err := end(ctx, pid, dir, []step{
		{func() { _ = signal(pid, unix.SIGTERM) }, orDefault(z.grace, defaultGrace) + orDefault(z.settle, defaultSettle)},
		{func() { _ = signal(pid, unix.SIGKILL) }, orDefault(z.settle, defaultSettle)},
	}); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, pidFile))
	_ = os.Remove(filepath.Join(dir, vsockSocket))
	// Count the VM as stopped once the framework lets go of its disks, so whatever comes next finds them free
	return disksFree(ctx, newVZSpec(dir, Machine{}).Disks, orDefault(z.release, defaultRelease))
}

// Delete stops the VM and removes its folder with everything in it.
func (z VZ) Delete(ctx context.Context, name string) error {
	// Hand back a VM that keeps running
	if err := z.Stop(ctx, name); err != nil {
		return err
	}
	return os.RemoveAll(vmDir(name))
}

// vzSpec is what the framework boots a VM with, besides the devices every VM has: an entropy source, a memory
// balloon and a vsock device as the one link to the host.
type vzSpec struct {
	// CPUs is how many processors the VM sees.
	CPUs uint
	// Memory is the size of the VM's memory, in bytes, in whole MiB as the framework takes it.
	Memory uint64
	// EFIVars is the store of the VM's EFI variables, made at its first boot.
	EFIVars string
	// MachineID is the file that keeps the VM's machine identifier, made at its first boot.
	MachineID string
	// Disks are the VM's disks, in the order the guest sees them.
	Disks []vzDisk
	// Serial is the log of the VM's console.
	Serial string
}

// vzDisk is one of a VM's disks.
type vzDisk struct {
	// Path is the disk's raw image.
	Path string
	// ReadOnly keeps the guest's writes off the disk.
	ReadOnly bool `json:",omitempty"`
	// ID names the disk to the guest, which finds it by this name.
	ID string `json:",omitempty"`
}

// newVZSpec lays out the VM in a folder for the framework: its disk, its data disk known to the guest by its serial,
// and a read-only seed, its EFI store and machine identifier, and its console's log.
func newVZSpec(dir string, m Machine) vzSpec {
	return vzSpec{
		CPUs:      uint(max(m.CPUs, 0)),
		Memory:    uint64(max(m.Memory, 0)) &^ (1<<20 - 1),
		EFIVars:   filepath.Join(dir, efiFile),
		MachineID: filepath.Join(dir, idFile),
		Disks: []vzDisk{
			{Path: filepath.Join(dir, diskFile)},
			{Path: filepath.Join(dir, dataFile), ID: dataSerial},
			{Path: filepath.Join(dir, seedFile), ReadOnly: true},
		},
		Serial: filepath.Join(dir, serialLog),
	}
}

// vzVM is a VM the framework runs, reached through its vsock device.
type vzVM interface {
	relay.Device
	// RequestStop asks the guest to power off, as the power button does.
	RequestStop() error
	// Stop ends the VM through the framework at once.
	Stop() error
	// Stopped hands over the VM's end once it stops, empty where it stopped cleanly.
	Stopped() <-chan error
}

// RunVZ runs the VM in a folder in Apple's Virtualization framework in this process until it stops, serving the VM's
// vsock device on the folder's sockets and noting each step of the VM's life on the folder's trail. The last boot's
// console stays beside the new one. Once the context ends, it asks the guest to power off and stops the VM through the
// framework where the guest is still up at the grace's end.
func RunVZ(ctx context.Context, dir string) error {
	f, err := openTrail(dir, trailLimit)
	// Hand back a trail that fails to open
	if err != nil {
		return err
	}
	defer f.Close()
	trail := log.New(f, "", trailFlags)
	m, err := readMachine(dir)
	// Hand back a machine that fails to read
	if err != nil {
		trail.Printf("read the machine: %v", err)
		return err
	}
	// Note a last console that stays in place, which the new boot then writes over
	if err := keepLastConsole(dir); err != nil {
		trail.Printf("keep the last boot's console: %v", err)
	}
	trail.Printf("boot with %d processors and %d MiB of memory", m.CPUs, m.Memory>>20)
	vm, err := boot(newVZSpec(dir, m), trail)
	// Hand back a VM that fails to boot
	if err != nil {
		trail.Printf("boot: %v", err)
		return err
	}
	return runVZ(ctx, vm, filepath.Join(dir, vsockSocket), defaultGrace, trail)
}

// openTrail opens the trail of the VM's process in a folder to add to it, so it carries every start of the VM in turn,
// moving aside to one older file at the limit in bytes.
func openTrail(dir string, limit int64) (*rotate.File, error) {
	return rotate.Open(filepath.Join(dir, trailLog), limit)
}

// keepLastConsole moves the console of the VM's last boot aside under its own name, so the new boot's console starts
// a log of its own while the last one stays readable. A VM's first boot has none to keep.
func keepLastConsole(dir string) error {
	err := os.Rename(filepath.Join(dir, serialLog), filepath.Join(dir, lastSerialLog))
	// Go on where the VM has yet to boot
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// runVZ serves a running VM's vsock device beside a socket and keeps sending the guest the host's wall clock, as the
// framework offers the guest no clock of its own, until the VM stops. Every connection into the guest waits for the
// guest's word that it is up, so each one meets a guest whose vsock device is live. Once the context ends, it asks the
// guest to power off, noting a request the guest is yet to take, and stops the VM through the framework at the grace's
// end, as vfkit does. The trail notes the guest's word, the request, a forced stop and the VM's end.
func runVZ(ctx context.Context, vm vzVM, socket string, grace time.Duration, trail *log.Logger) error {
	serving, stopServing := context.WithCancel(context.Background())
	var kept sync.WaitGroup
	defer func() {
		stopServing()
		kept.Wait()
	}()
	served := make(chan error, 1)
	up := &hearing{Device: vm, port: relay.ReadyPort, heard: make(chan struct{})}
	go func() { served <- relay.VsockHost{Socket: socket}.Serve(serving, up) }()
	kept.Go(func() {
		clock.Keep(serving, clock.Wall{}, func(ctx context.Context) (net.Conn, error) { return up.Connect(ctx, GuestClockPort) })
	})
	kept.Go(func() {
		// Note the guest's word once it arrives while the VM runs
		select {
		case <-up.heard:
			trail.Print("the guest says it is up")
		case <-serving.Done():
		}
	})
	asked := ctx.Done()
	var forced <-chan time.Time
	// Serve the VM until it stops, asking the guest to power off once the context ends and stopping it at the grace's end
	for {
		// Wait for the ask, the grace's end, the stop or the serve
		select {
		case <-asked:
			asked = nil
			forced = time.After(grace)
			trail.Print("ask the guest to power off")
			// Note a request the guest is yet to take, which the grace's end then settles
			if err := vm.RequestStop(); err != nil {
				trail.Printf("ask the guest to power off: %v", err)
			}
		case <-forced:
			forced = nil
			trail.Print("stop the VM at the grace's end")
			// Hand back a VM the framework fails to stop
			if err := vm.Stop(); err != nil {
				trail.Printf("stop the VM: %v", err)
				return fmt.Errorf("stop the VM: %w", err)
			}
		case err := <-served:
			trail.Printf("serve the VM's vsock device: %v", err)
			return fmt.Errorf("serve the VM's vsock device: %w", err)
		case err := <-vm.Stopped():
			stopServing()
			err = errors.Join(err, <-served)
			// Note the VM's end in the framework's words where it failed
			if err != nil {
				trail.Printf("the VM stopped: %v", err)
				return err
			}
			trail.Print("the VM stopped")
			return nil
		}
	}
}

// hearing is a VM's vsock device that marks the first connection the guest opens to one host port, such as the
// guest's word that it is up, and holds every connection into the guest until then.
type hearing struct {
	relay.Device
	// port is the host port whose first connection the device marks.
	port uint32
	// heard closes at the guest's first connection to the port.
	heard chan struct{}
	// once closes heard a single time.
	once sync.Once
}

// Listen takes the guest's connections to a port on the host, marking the first one to the heard port.
func (h *hearing) Listen(port uint32) (net.Listener, error) {
	l, err := h.Device.Listen(port)
	// Hand over other ports and a failed listen as they are
	if err != nil || port != h.port {
		return l, err
	}
	return heardListener{Listener: l, hearing: h}, nil
}

// Connect opens a connection to a port the guest serves once the guest opened the heard port, and hands back the
// context's end where that comes first.
func (h *hearing) Connect(ctx context.Context, port uint32) (net.Conn, error) {
	// Wait for the guest's first connection to the heard port, or hand back the context's end
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.heard:
	}
	return h.Device.Connect(ctx, port)
}

// heardListener is the listener on the heard port, which marks its first connection.
type heardListener struct {
	net.Listener
	hearing *hearing
}

// Accept hands over the guest's next connection, marking the port heard at the first one.
func (l heardListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	// Mark the port heard once a connection arrives
	if err == nil {
		l.hearing.once.Do(func() { close(l.hearing.heard) })
	}
	return c, err
}
