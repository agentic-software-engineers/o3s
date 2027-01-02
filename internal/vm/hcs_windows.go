//go:build windows

package vm

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// minimumBuild is the first Windows build whose Host Compute Service runs the shutdown, heartbeat and time sync
// services of schema 2.5, Windows Server 2022.
const minimumBuild = 20348

// vmGroup is the group every VM's worker process belongs to, NT VIRTUAL MACHINE\Virtual Machines.
const vmGroup = "S-1-5-83-0"

var (
	// ErrOldWindows marks a Windows release older than the one whose Host Compute Service runs the home's VM.
	ErrOldWindows = fmt.Errorf("the home's VM runs on Windows 11 or Windows Server 2022 and later, build %d onward", minimumBuild)
	// ErrNoHyperV marks a machine whose Hyper-V platform is off, which comes with Windows Pro, Enterprise, Education and
	// Server, and which an administrator turns on once.
	ErrNoHyperV = errors.New("this machine lacks the Hyper-V platform, which runs the home's VM on Windows and comes with Windows Pro, Enterprise, Education and Server, Windows Home lacking it, turn it on once as an administrator")
	// ErrNoHyperVGroup marks a user outside Hyper-V Administrators, which an administrator adds the user to once.
	ErrNoHyperVGroup = errors.New("this user is outside the Hyper-V Administrators group, which runs the home's VM on Windows, join it once as an administrator")
)

// HCS runs each home's VM as a compute system of the Host Compute Service, which keeps running after o3s ends, with
// Hyper-V sockets as the VM's one link to the host. Its user, a member of Hyper-V Administrators, owns the VM's files.
type HCS struct {
	// Proxy is the o3s an SSH client runs to reach the VM, this o3s where empty.
	Proxy string
	// grace is how long a VM has to power off once asked, the default where empty.
	grace time.Duration
	// settle is how long the end of a stop waits for the VM, the default where empty.
	settle time.Duration
}

// HCS is a driver on Windows.
var _ Driver = HCS{}

// Engine names the engine homes record for this driver.
func (HCS) Engine() string { return homes.HCS }

// Native is the driver this host system runs a home's VM with.
type Native = HCS

// Needs names what this host needs to run the VMs: a recent enough Windows, the Hyper-V platform, and a user in Hyper-V
// Administrators or an administrator's full rights.
func (HCS) Needs() []need.Need {
	build := need.Need{Name: "Windows build", Met: true, Says: "Windows 11 or Windows Server 2022"}
	// Name the update where Windows is older than the service needs
	if windows.RtlGetVersion().BuildNumber < minimumBuild {
		build = need.Need{Name: "Windows build", Says: "fix: update to Windows 11 or Windows Server 2022", Err: ErrOldWindows}
	}
	platform := need.Need{Name: "Hyper-V platform", Met: true, Says: "Hyper-V platform on"}
	// Name the fix where the machine's Hyper-V platform is off
	if computecore.Load() != nil {
		platform = need.Need{Name: "Hyper-V platform", Says: "fix: turn on the Hyper-V platform once as an administrator", Err: ErrNoHyperV}
	}
	return []need.Need{build, platform, hyperVGroup()}
}

// hyperVGroup names whether the user belongs to a group that runs VMs, Hyper-V Administrators or an administrator with
// full rights.
func hyperVGroup() need.Need {
	missing := need.Need{Name: "Hyper-V Administrators", Says: "fix: join Hyper-V Administrators once as an administrator", Err: ErrNoHyperVGroup}
	// Look for the user in each group that runs VMs
	for _, group := range []windows.WELL_KNOWN_SID_TYPE{windows.WinBuiltinHyperVAdminsSid, windows.WinBuiltinAdministratorsSid} {
		sid, err := windows.CreateWellKnownSid(group)
		// Hand back a group that stays unnamed as the error it meets
		if err != nil {
			missing.Err = err
			return missing
		}
		// Accept the user where the token holds the group
		if member, err := windows.Token(0).IsMember(sid); err == nil && member {
			return need.Need{Name: "Hyper-V Administrators", Met: true, Says: "you may run VMs"}
		}
	}
	return missing
}

// Vsock is the host side of the running VM's Hyper-V sockets, addressed by the GUID the service gives the VM, and
// empty for a VM that runs nowhere the service can name.
func (HCS) Vsock(name string) relay.VsockHost {
	system, err := openSystem(systemID(name, vmDir(name)))
	// Leave the address empty for a VM the service lacks
	if err != nil {
		return relay.VsockHost{}
	}
	defer system.close()
	props, err := system.properties(context.Background())
	// Leave the address empty for a VM whose properties stay out of reach
	if err != nil {
		return relay.VsockHost{}
	}
	return relay.VsockHost{VM: props.RuntimeID}
}

// Create makes the VM's keys, its seed, its empty data disk and its disk from the base image, at the machine's sizes,
// and gives a VM that already exists the machine's processors and memory for its next start. The disk comes last, so a
// VM reads as created once all of it is in place.
func (h HCS) Create(ctx context.Context, m Machine) error {
	dir := vmDir(m.Name)
	disk := filepath.Join(dir, rootDisk)
	// Resize a VM that exists, which takes the new size at its next start
	if _, err := os.Stat(disk); err == nil {
		return resize(dir, m)
	}
	m.Data = cmp.Or(m.Data, defaultData)
	packed, b, err := h.base(ctx, releaseImage)
	// Hand back a base image out of reach
	if err != nil {
		return err
	}
	m.Image = b
	// Hand back a folder, machine, keys or seed that fail to appear
	if err := newFolder(dir, m, seedISO); err != nil {
		return err
	}
	// Hand back a data disk that fails to appear
	if err := newVHDX(filepath.Join(dir, dataDisk), m.Data); err != nil {
		return err
	}
	return unpackVHDX(packed, disk, m.Disk)
}

// Start grows the VM's data disk to the machine's size, makes the VM's compute system and boots it, its console in the
// VM's folder while it starts, and waits until the guest says it is up. The VM keeps running after the caller ends. A
// VM with a staged image boots it, and boots its earlier image again where the new one fails to come up. A VM that runs
// already stays as it is.
func (h HCS) Start(ctx context.Context, name string) error {
	status, err := h.Status(ctx, name)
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
	return bootRoot(ctx, dir, rootsIn(dir, rootDisk), func(ctx context.Context) error {
		return h.boot(ctx, name)
	}, func(ctx context.Context) error {
		return h.Stop(ctx, name)
	})
}

// NewImage reports whether the running release ships the VM a base image other than the one it boots or has staged.
func (HCS) NewImage(ctx context.Context, name string) (bool, error) {
	return newImage(ctx, name, rootDisk)
}

// Waiting reads what the VM holds staged for its next start, and the urgent fix it brings.
func (HCS) Waiting(ctx context.Context, name string) (Waiting, error) {
	return waiting(ctx, name, rootDisk)
}

// Staged reports when the image the VM takes at its next start was staged, the zero time where none waits.
func (HCS) Staged(_ context.Context, name string) (time.Time, error) {
	return staged(name, rootDisk)
}

// Stage makes a root disk from the running release's base image beside the one the VM boots, at the machine's size,
// which the VM takes at its next start, and reports whether a new image waits.
func (h HCS) Stage(ctx context.Context, name string) (bool, error) {
	return stage(ctx, name, rootDisk, dataDisk, func(ctx context.Context) (string, Base, error) {
		return h.base(ctx, currentImage)
	}, unpackVHDX)
}

// boot makes a created VM's compute system, boots it and waits until the guest says it is up.
func (h HCS) boot(ctx context.Context, name string) error {
	dir := vmDir(name)
	m, err := readMachine(dir)
	// Hand back a machine out of reach
	if err != nil {
		return err
	}
	// Hand back a data disk that fails to grow
	if err := growVHDX(filepath.Join(dir, dataDisk), m.Data); err != nil {
		return err
	}
	proxy, err := self(h.Proxy)
	// Hand back an o3s that fails to find itself
	if err != nil {
		return err
	}
	// Hand back an SSH entry that stays unwritten
	if err := writeSSHConfig(dir, name, proxy); err != nil {
		return err
	}
	user, err := currentUser()
	// Hand back a user that stays unnamed
	if err != nil {
		return err
	}
	id := systemID(name, dir)
	// Let the VM open its folder and every disk in it
	for _, path := range []string{dir, filepath.Join(dir, rootDisk), filepath.Join(dir, seedISO), filepath.Join(dir, dataDisk)} {
		// Hand back a file the VM stays kept from
		if err := grantVMAccess(id, path); err != nil {
			return err
		}
	}
	serial, err := serveSerial(id, user, filepath.Join(dir, serialLog))
	// Hand back a console that fails to open
	if err != nil {
		return err
	}
	defer serial.Close()
	doc, err := computeSystem(computeConfig{Machine: m, Folder: dir, ID: id, User: user})
	// Hand back a document that fails to write
	if err != nil {
		return err
	}
	// Hand back a compute system a stopped VM left behind that fails to end, so the new one takes the machine's sizes
	if err := endLeftover(ctx, id); err != nil {
		return err
	}
	system, err := createSystem(ctx, id, doc)
	// Hand back a compute system the service refuses
	if err != nil {
		return err
	}
	defer system.close()
	props, err := system.properties(ctx)
	// Hand back a VM whose address stays unknown, ending the VM yet to start
	if err != nil {
		return errors.Join(err, system.terminate(ctx))
	}
	ready, err := relay.VsockHost{VM: props.RuntimeID}.Listen(relay.Ready)
	// Hand back a ready port that fails to listen, ending the VM yet to start
	if err != nil {
		return errors.Join(err, system.terminate(ctx))
	}
	defer ready.Close()
	// Hand back a VM that fails to boot, ending its compute system
	if err := system.start(ctx); err != nil {
		return errors.Join(err, system.terminate(ctx))
	}
	w := watchStop(ctx, system)
	defer w.stop()
	return awaitReady(ctx, ready, w.ended, func() error {
		// Hand back the look that failed while the VM started
		if w.err != nil {
			return fmt.Errorf("the VM's state while starting: %w", w.err)
		}
		return fmt.Errorf("the VM stopped while starting, its console in %s", filepath.Join(dir, serialLog))
	}, readyTimeout)
}

// endLeftover ends the compute system a stopped VM left behind under an ID, and lets go of it.
func endLeftover(ctx context.Context, id string) error {
	old, err := openSystem(id)
	// Finish where no compute system is left
	if isNotFound(err) {
		return nil
	}
	// Hand back a service that fails to answer
	if err != nil {
		return err
	}
	defer old.close()
	return old.terminate(ctx)
}

// stopWatch looks at a compute system until its VM stops or a look fails, and closes its channel then, with the
// failure where a look failed.
type stopWatch struct {
	// ended closes once the VM stops or a look fails.
	ended chan struct{}
	// err is the failed look's error, read once ended closes.
	err error
	// done ends the watch, and watching closes once it has.
	done, watching chan struct{}
}

// watchStop starts a watch on a compute system, which its stop ends, so the handle outlives every look.
func watchStop(ctx context.Context, system hcsSystem) *stopWatch {
	w := &stopWatch{ended: make(chan struct{}), done: make(chan struct{}), watching: make(chan struct{})}
	// Look at the VM until it stops, a look fails, or the watch ends
	go func() {
		defer close(w.watching)
		tick := time.NewTicker(pollInterval)
		defer tick.Stop()
		// Look at every tick until the VM stops or the watch ends
		for {
			// Wait for the next look, and end with the watch
			select {
			case <-w.done:
				return
			case <-tick.C:
			}
			running, err := system.running(context.WithoutCancel(ctx))
			// Close the channel once the VM stops or a look fails, keeping the failure
			if err != nil || !running {
				w.err = err
				close(w.ended)
				return
			}
		}
	}()
	return w
}

// stop ends the watch and waits for its last look.
func (w *stopWatch) stop() {
	close(w.done)
	<-w.watching
}

// serveSerial copies what the VM's console writes to its pipe into the log, for as long as the VM starts. The pipe
// opens to the system, the VM's user and the VMs' worker processes alone.
func serveSerial(id, user, log string) (io.Closer, error) {
	l, err := winio.ListenPipe(serialPipe(id), &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;SY)(A;;GA;;;" + user + ")(A;;GA;;;" + vmGroup + ")"})
	// Hand back a pipe that fails to open
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	// Hand back a log that fails to open, closing the pipe
	if err != nil {
		return nil, errors.Join(err, l.Close())
	}
	// Copy each connection of the console into the log until the pipe closes
	go func() {
		defer f.Close()
		// Take every connection until the pipe closes
		for {
			c, err := l.Accept()
			// End once the pipe closes
			if err != nil {
				return
			}
			_, _ = io.Copy(f, c)
			_ = c.Close()
		}
	}()
	return l, nil
}

// currentUser names the user this process runs as by its security identifier.
func currentUser() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	// Hand back a user the token keeps to itself
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}

// Exec runs a command in the VM over SSH through the VM's own entry, with a terminal where the caller's input is one,
// and hands back the command's failure.
func (HCS) Exec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error {
	return sshExec(ctx, name, in, out, errOut, args...)
}

// Status reads the VM's state: Absent before it is created, Running while its compute system runs it, and Stopped
// otherwise.
func (HCS) Status(ctx context.Context, name string) (string, error) {
	dir := vmDir(name)
	_, err := os.Stat(filepath.Join(dir, rootDisk))
	// Name a VM yet to be created
	if errors.Is(err, fs.ErrNotExist) {
		return StatusAbsent, nil
	}
	// Hand back a disk whose presence stays unknown
	if err != nil {
		return "", err
	}
	system, err := openSystem(systemID(name, dir))
	// Name a VM whose compute system is gone
	if isNotFound(err) {
		return StatusStopped, nil
	}
	// Hand back a service that fails to answer
	if err != nil {
		return "", err
	}
	defer system.close()
	running, err := system.running(ctx)
	// Name the VM running where the service says so
	if err == nil && running {
		return StatusRunning, nil
	}
	return StatusStopped, err
}

// Stop asks the guest to power off through its shutdown service and waits for the VM to stop, up to the grace, then
// ends its compute system. A VM that is stopped already stays as it is.
func (h HCS) Stop(ctx context.Context, name string) error {
	system, err := openSystem(systemID(name, vmDir(name)))
	// Finish where the compute system is gone
	if isNotFound(err) {
		return nil
	}
	// Hand back a service that fails to answer
	if err != nil {
		return err
	}
	defer system.close()
	running, err := system.running(ctx)
	// Hand back a state the service keeps to itself
	if err != nil {
		return err
	}
	// Ask a running guest to power off, the request and the wait for it within the grace
	if running {
		grace, cancel := context.WithTimeout(ctx, orDefault(h.grace, defaultGrace))
		defer cancel()
		// Wait for the guest where it takes the request, and end the VM at once where it refuses
		if system.shutDown(grace) == nil {
			// Hand back a look at the VM that fails
			if _, err := system.awaitStop(grace); err != nil {
				return err
			}
		}
	}
	// Hand back a VM that refuses its end
	if err := system.terminate(ctx); err != nil {
		return err
	}
	settle, cancel := context.WithTimeout(ctx, orDefault(h.settle, defaultSettle))
	defer cancel()
	stopped, err := system.awaitStop(settle)
	// Hand back a VM that outlasts its end
	if err == nil && !stopped {
		return fmt.Errorf("the VM %s keeps running", name)
	}
	return err
}

// Delete stops the VM and removes its folder with everything in it.
func (h HCS) Delete(ctx context.Context, name string) error {
	// Hand back a VM that keeps running
	if err := h.Stop(ctx, name); err != nil {
		return err
	}
	return os.RemoveAll(vmDir(name))
}

// base hands back the packed base image of a source a VM's disk starts from, downloaded once per image into the data
// folder, and the image it is.
func (h HCS) base(ctx context.Context, pick func(context.Context) (source, error)) (string, Base, error) {
	s, err := pick(ctx)
	// Hand back an image out of reach
	if err != nil {
		return "", Base{}, err
	}
	dir := filepath.Join(paths.Data(), "images", s.base.Sum)
	packed := filepath.Join(dir, "base.raw.zst")
	// Take the image downloaded before
	if _, err := os.Stat(packed); err == nil {
		return packed, s.base, nil
	}
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", Base{}, err
	}
	return packed, s.base, s.save(ctx, packed)
}
