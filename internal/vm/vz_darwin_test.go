package vm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/google/go-cmp/cmp"
	"golang.org/x/sys/unix"

	"github.com/agentic-software-engineers/o3s/internal/clocktest"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// aVMProcess starts a process that stands for the VM's process, named by its command and folder as the VM's process
// is, which ends at a termination signal where it heeds one, records it in the VM's folder, and ends it with the test.
// Its channel closes once the process ends.
func aVMProcess(t *testing.T, dir string, heedsTerm bool) (*exec.Cmd, chan struct{}) {
	t.Helper()
	script := "trap '' TERM; while sleep 1; do :; done"
	// Let the process end at a termination signal where it heeds one
	if heedsTerm {
		script = "trap 'exit 0' TERM; while sleep 1; do :; done"
	}
	cmd := exec.CommandContext(t.Context(), "sh", "-c", script, "o3s", runCommand, dir)
	// Stop when the process fails to start
	if err := cmd.Start(); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	ended := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(ended)
	}()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	_ = os.WriteFile(filepath.Join(dir, pidFile), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
	// Hand the process over once it reads as the VM's process
	for !running(cmd.Process.Pid, dir) {
		time.Sleep(time.Millisecond)
	}
	return cmd, ended
}

// The framework boots the VM from its disk, its data disk known to the guest by its serial and a read-only seed, with
// its EFI store, its machine identifier and its console's log in the VM's folder.
func TestVZSpecBootsFromTheVMsFolder(t *testing.T) {
	dir := filepath.Join(fixture.HomeDir, fixture.VMName)
	m := Machine{Name: fixture.VMName, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory + 1, Disk: fixture.VMDisk, Data: fixture.VMData}

	got, err := json.MarshalIndent(newVZSpec(dir, m), "", "  ")

	// Stop when the spec fails to write down
	if err != nil {
		t.Fatalf("json.MarshalIndent() = %v", err)
	}
	golden.RequireEqual(t, string(got)+"\n")
}

// A VM yet to be created reads as absent.
func TestVZStatusOfAMissingVMIsAbsent(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	got, err := VZ{}.Status(t.Context(), fixture.VMName)

	// Require the VM read as absent
	if err != nil || got != "Absent" {
		t.Errorf("Status() = %q, %v, want Absent", got, err)
	}
}

// A VM whose process is gone reads as stopped, and the record of the process that is gone goes too.
func TestVZStatusOfAStalePIDFileIsStopped(t *testing.T) {
	dir := aVM(t)
	cmd, ended := aVMProcess(t, dir, true)
	_ = cmd.Process.Kill()
	<-ended

	got, err := VZ{}.Status(t.Context(), fixture.VMName)

	_, gone := os.Stat(filepath.Join(dir, pidFile))
	// Require the VM read as stopped and the record removed
	if err != nil || got != "Stopped" || !errors.Is(gone, fs.ErrNotExist) {
		t.Errorf("Status() = %q, %v, record %v, want Stopped and the record removed", got, err, gone)
	}
}

// A VM whose process runs reads as running.
func TestVZStatusOfARunningVMIsRunning(t *testing.T) {
	dir := aVM(t)
	aVMProcess(t, dir, true)

	got, err := VZ{}.Status(t.Context(), fixture.VMName)

	// Require the VM read as running
	if err != nil || got != "Running" {
		t.Errorf("Status() = %q, %v, want Running", got, err)
	}
}

// A VM whose guest powers off once asked stops there, its record removed.
func TestVZStopAsksTheGuestToPowerOff(t *testing.T) {
	dir := aVM(t)
	_, ended := aVMProcess(t, dir, true)

	err := VZ{grace: time.Minute, settle: time.Minute}.Stop(t.Context(), fixture.VMName)

	_, left := os.Stat(filepath.Join(dir, pidFile))
	// Require the process ended
	select {
	case <-ended:
	case <-time.After(time.Minute):
		t.Errorf("Stop() left the VM's process running")
	}
	// Require the record removed
	if err != nil || !errors.Is(left, fs.ErrNotExist) {
		t.Errorf("Stop() = %v, record %v, want a clean stop and the record removed", err, left)
	}
}

// A VM whose guest keeps running once asked has its process killed.
func TestVZStopKillsAVMThatKeepsRunning(t *testing.T) {
	dir := aVM(t)
	_, ended := aVMProcess(t, dir, false)

	err := VZ{grace: time.Millisecond, settle: 5 * time.Second}.Stop(t.Context(), fixture.VMName)

	_, left := os.Stat(filepath.Join(dir, pidFile))
	// Require the process ended
	select {
	case <-ended:
	case <-time.After(time.Minute):
		t.Errorf("Stop() left the VM's process running")
	}
	// Require the record removed
	if err != nil || !errors.Is(left, fs.ErrNotExist) {
		t.Errorf("Stop() = %v, record %v, want a clean stop and the record removed", err, left)
	}
}

// errRefused is the fake guest's answer to a request to power off that it refuses.
var errRefused = errors.New("the guest refuses to power off")

// fakeVZ stands for a VM the framework runs: a guest that powers off at a request where it takes one, and a framework
// that stops it at once when told to.
type fakeVZ struct {
	dir      string
	takes    bool
	stopped  chan error
	requests chan struct{}
	forced   chan struct{}
	// clock is the host's end of the guest's clock port, which the guest leaves unserved where it is empty.
	clock net.Conn
	// listening carries each port the host takes the guest's connections on, once it listens there.
	listening chan uint32
	// dials carries each guest port the host opens a connection to.
	dials chan uint32
}

// aFakeVZ makes a fake VM whose guest takes a request to power off or refuses it, with its device's sockets in a short
// folder.
func aFakeVZ(t *testing.T, takes bool) *fakeVZ {
	t.Helper()
	return &fakeVZ{
		dir: sockettest.Dir(t), takes: takes, stopped: make(chan error, 1), requests: make(chan struct{}, 1), forced: make(chan struct{}, 1),
		listening: make(chan uint32, 64), dials: make(chan uint32, 64),
	}
}

// Listen takes the guest's connections to a port on a socket of its own, and names the port once it listens.
func (f *fakeVZ) Listen(port uint32) (net.Listener, error) {
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", f.guestSide(port))
	// Name the port only once the listen holds
	if err == nil {
		f.listening <- port
	}
	return l, err
}

// guestSide is the socket the fake guest opens its connections to a host port on.
func (f *fakeVZ) guestSide(port uint32) string {
	return filepath.Join(f.dir, strconv.Itoa(int(port)))
}

// awaitListening waits until the host listens on a port for the guest's connections.
func (f *fakeVZ) awaitListening(t *testing.T, port uint32) {
	t.Helper()
	// Take each port the host listens on until the one wanted arrives
	for {
		select {
		case p := <-f.listening:
			// End the wait at the port wanted
			if p == port {
				return
			}
		case <-t.Context().Done():
			t.Fatalf("Setup: the host never listened on port %d", port)
		}
	}
}

// sayUp opens the fake guest's connection to the host's ready port, as the guest does once it is up.
func (f *fakeVZ) sayUp(t *testing.T) {
	t.Helper()
	c, err := (&net.Dialer{}).DialContext(t.Context(), "unix", f.guestSide(relay.ReadyPort))
	// Stop when the host's ready port turns the guest away
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	_, _ = io.WriteString(c, "ready\n")
	_ = c.Close()
}

// Connect names each guest port the host dials, hands over the host's end of the guest's clock port where the test
// gives one, and finds every other guest port unserved.
func (f *fakeVZ) Connect(_ context.Context, port uint32) (net.Conn, error) {
	f.dials <- port
	// Hand over the clock's connection where the test gives one
	if port == GuestClockPort && f.clock != nil {
		return f.clock, nil
	}
	return nil, errRefused
}

// RequestStop powers the guest off where it takes the request, and refuses it otherwise.
func (f *fakeVZ) RequestStop() error {
	f.requests <- struct{}{}
	// Refuse the request where the guest is yet to take one
	if !f.takes {
		return errRefused
	}
	f.stopped <- nil
	return nil
}

// Stop ends the VM at once.
func (f *fakeVZ) Stop() error {
	f.forced <- struct{}{}
	f.stopped <- nil
	return nil
}

// Stopped hands over the VM's end.
func (f *fakeVZ) Stopped() <-chan error { return f.stopped }

// A guest that powers off once asked ends the run at its own power off.
func TestRunVZEndsAtTheGuestsPowerOff(t *testing.T) {
	f := aFakeVZ(t, true)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := runVZ(ctx, f, filepath.Join(f.dir, vsockSocket), time.Minute, log.New(io.Discard, "", 0))

	// Require a clean end after one request, the framework left idle
	if err != nil || len(f.requests) != 1 || len(f.forced) != 0 {
		t.Errorf("runVZ() = %v, requests %d, forced %d, want a clean end, one request and no forced stop", err, len(f.requests), len(f.forced))
	}
}

// A connection into a guest that is yet to say it is up waits for the guest, and ends with its context without
// reaching the device.
func TestHearingHoldsAConnectionUntilTheGuestIsUp(t *testing.T) {
	f := aFakeVZ(t, true)
	h := &hearing{Device: f, port: relay.ReadyPort, heard: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := h.Connect(ctx, relay.SSHPort)

	// Require the context's end and no dial into the guest
	if !errors.Is(err, context.Canceled) || len(f.dials) != 0 {
		t.Errorf("Connect() = %v, dials %d, want the context's end and no dial into the guest", err, len(f.dials))
	}
}

// A connection into the guest reaches the device once the guest opened its ready port.
func TestHearingReachesTheGuestOnceItIsUp(t *testing.T) {
	f := aFakeVZ(t, true)
	h := &hearing{Device: f, port: relay.ReadyPort, heard: make(chan struct{})}
	l, err := h.Listen(relay.ReadyPort)
	// Stop when the ready port fails to listen
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	f.sayUp(t)
	c, err := l.Accept()
	// Stop when the guest's word fails to arrive
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	_ = c.Close()

	_, err = h.Connect(t.Context(), relay.SSHPort)

	// Require the dial into the guest, which the fake guest leaves unserved
	if !errors.Is(err, errRefused) || len(f.dials) != 1 {
		t.Errorf("Connect() = %v, dials %d, want one dial into the guest", err, len(f.dials))
	}
}

// A VM's process sends the guest the host's wall clock on the guest's clock port once the guest says it is up.
func TestRunVZSendsTheGuestTheHostsClockOnceItIsUp(t *testing.T) {
	f := aFakeVZ(t, true)
	guest, host := net.Pipe()
	f.clock = host
	ctx, cancel := context.WithCancel(t.Context())
	ran := make(chan error, 1)
	before := time.Now()

	go func() {
		ran <- runVZ(ctx, f, filepath.Join(f.dir, vsockSocket), time.Minute, log.New(io.Discard, "", 0))
	}()
	f.awaitListening(t, relay.ReadyPort)
	f.sayUp(t)
	line, readErr := bufio.NewReader(guest).ReadString('\n')
	after := time.Now()
	cancel()
	err := <-ran
	nsec, parseErr := strconv.ParseInt(strings.TrimSpace(line), 10, 64)
	off := clocktest.Off(before, after, time.Unix(0, nsec))

	// Require a sample of the host's clock taken within the run and a clean end
	if readErr != nil || parseErr != nil || off != 0 || err != nil {
		t.Errorf("sample %q, %v, %v, %v off the run, runVZ() = %v, want the host's time and a clean end", line, readErr, parseErr, off, err)
	}
}

// A guest that refuses the request keeps its VM running through the grace, and the framework stops the VM at its end.
func TestRunVZStopsAGuestThatRefusesTheRequest(t *testing.T) {
	f := aFakeVZ(t, false)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var trail bytes.Buffer

	err := runVZ(ctx, f, filepath.Join(f.dir, vsockSocket), time.Millisecond, log.New(&trail, "", 0))

	// Require a clean end through a forced stop, with the refusal in the trail
	if err != nil || len(f.forced) != 1 || !strings.Contains(trail.String(), errRefused.Error()) {
		t.Errorf("runVZ() = %v, forced %d, trail %q, want a clean end through one forced stop and the refusal noted", err, len(f.forced), trail.String())
	}
}

// notes is a trail whose every line arrives on a channel, in the order the VM's process writes them.
type notes chan string

// Write hands the line over without its line break.
func (n notes) Write(p []byte) (int, error) {
	n <- strings.TrimSpace(string(p))
	return len(p), nil
}

// A VM's process notes the guest's word that it is up, the request to power off and the VM's stop, in turn.
func TestRunVZNotesEachStepOfTheVMsLife(t *testing.T) {
	f := aFakeVZ(t, true)
	n := make(notes, 64)
	ctx, cancel := context.WithCancel(t.Context())
	ran := make(chan error, 1)

	go func() { ran <- runVZ(ctx, f, filepath.Join(f.dir, vsockSocket), time.Minute, log.New(n, "", 0)) }()
	f.awaitListening(t, relay.ReadyPort)
	f.sayUp(t)
	got := []string{<-n}
	cancel()
	err := <-ran
	close(n)
	// Take every later note the run left
	for line := range n {
		got = append(got, line)
	}

	// Require each step noted in turn and a clean end
	want := []string{"the guest says it is up", "ask the guest to power off", "the VM stopped"}
	if diff := cmp.Diff(want, got); diff != "" || err != nil {
		t.Errorf("runVZ() = %v, notes (-want +got):\n%s", err, diff)
	}
}

// The trail of the VM's process carries on across starts, so a restart leaves the starts before it readable.
func TestVZTrailCarriesOnAcrossStarts(t *testing.T) {
	dir := t.TempDir()

	// Note one line at each of two starts
	for range 2 {
		f, err := openTrail(dir, trailLimit)
		// Stop when the trail fails to open
		if err != nil {
			t.Fatalf("openTrail() = %v", err)
		}
		log.New(f, "", 0).Print(fixture.Message)
		_ = f.Close()
	}

	// Require both starts' lines in turn
	got, err := os.ReadFile(filepath.Join(dir, trailLog))
	if want := fixture.Message + "\n" + fixture.Message + "\n"; err != nil || string(got) != want {
		t.Errorf("the trail = %q, %v, want %q", got, err, want)
	}
}

// A trail that outgrows its limit moves aside to one older file, so a long-lived VM's trail stays bounded.
func TestVZTrailStaysWithinItsLimit(t *testing.T) {
	dir := t.TempDir()
	line := fixture.Message + "\n"
	f, err := openTrail(dir, int64(2*len(line)))
	// Stop when the trail fails to open
	if err != nil {
		t.Fatalf("openTrail() = %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })

	// Note more lines than two trails of the limit hold
	for range 3 {
		log.New(f, "", 0).Print(fixture.Message)
	}

	// Require the newest line alone in the trail and the two before it in the older file
	current, _ := os.ReadFile(filepath.Join(dir, trailLog))
	older, _ := os.ReadFile(filepath.Join(dir, trailLog+".1"))
	if diff := cmp.Diff([]string{line, line + line}, []string{string(current), string(older)}); diff != "" {
		t.Errorf("trails (-want +got):\n%s", diff)
	}
}

// A new boot keeps the console of the VM's last boot beside its own, so a restart leaves the last boot readable.
func TestVZKeepsTheLastBootsConsole(t *testing.T) {
	dir := t.TempDir()
	// Stop when the last boot's console fails to appear
	if err := os.WriteFile(filepath.Join(dir, serialLog), []byte(fixture.Message), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := keepLastConsole(dir)

	// Require the last boot's console under its own name and the place of the new one free
	last, readErr := os.ReadFile(filepath.Join(dir, lastSerialLog))
	_, current := os.Stat(filepath.Join(dir, serialLog))
	if err != nil || readErr != nil || string(last) != fixture.Message || !errors.Is(current, fs.ErrNotExist) {
		t.Errorf("keepLastConsole() = %v, last console %q, %v, current console %v, want the last console kept and the current one free", err, last, readErr, current)
	}
}

// A VM's first boot has no console to keep and goes on.
func TestVZFirstBootHasNoConsoleToKeep(t *testing.T) {
	err := keepLastConsole(t.TempDir())

	// Require the boot to go on
	if err != nil {
		t.Errorf("keepLastConsole() = %v, want none", err)
	}
}

// held locks a disk the way the framework does while a VM runs from it, until the test lets go.
func held(t *testing.T, path string) func() {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	// Stop when the disk fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the disk fails to lock
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return func() { _ = f.Close() }
}

// A start waits for the framework to let go of the VM's writable disks, and goes on once they are free.
func TestVZDisksFreeWaitsForTheFrameworkToLetGo(t *testing.T) {
	disk := filepath.Join(t.TempDir(), diskFile)
	letGo := held(t, disk)
	time.AfterFunc(3*pollInterval, letGo)

	err := disksFree(t.Context(), []vzDisk{{Path: disk}}, time.Minute)

	// Require the wait to end with the disk free
	if err != nil {
		t.Errorf("disksFree() = %v, want nil", err)
	}
}

// A start turns away a writable disk the framework keeps holding past the wait.
func TestVZDisksFreeNamesADiskHeldPastTheWait(t *testing.T) {
	disk := filepath.Join(t.TempDir(), diskFile)
	held(t, disk)

	err := disksFree(t.Context(), []vzDisk{{Path: disk}}, pollInterval)

	// Require the held disk named
	if !errors.Is(err, ErrDiskHeld) || !strings.Contains(err.Error(), disk) {
		t.Errorf("disksFree() = %v, want %v naming %s", err, ErrDiskHeld, disk)
	}
}

// A start leaves a disk the guest only reads to the framework, which shares it.
func TestVZDisksFreePassesOverAReadOnlyDisk(t *testing.T) {
	seed := filepath.Join(t.TempDir(), seedFile)
	held(t, seed)

	err := disksFree(t.Context(), []vzDisk{{Path: seed, ReadOnly: true}}, pollInterval)

	// Require the read-only disk passed over
	if err != nil {
		t.Errorf("disksFree() = %v, want nil", err)
	}
}

// A disk yet to be made counts as free, so a VM that never ran stops at once.
func TestVZDisksFreeCountsAMissingDiskAsFree(t *testing.T) {
	err := disksFree(t.Context(), []vzDisk{{Path: filepath.Join(t.TempDir(), diskFile)}}, pollInterval)

	// Require the missing disk counted as free
	if err != nil {
		t.Errorf("disksFree() = %v, want nil", err)
	}
}

// A stop returns once the framework lets go of the VM's disks, so whatever comes next finds them free.
func TestVZStopWaitsForTheFrameworkToLetGoOfTheDisks(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dir := vmDir(fixture.VMName)
	// Stop when the VM's folder fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	letGo := held(t, filepath.Join(dir, dataFile))
	time.AfterFunc(3*pollInterval, letGo)

	err := VZ{release: time.Minute}.Stop(t.Context(), fixture.VMName)

	// Require the stop to end with the disk free
	if free, freeErr := diskFree(filepath.Join(dir, dataFile)); err != nil || freeErr != nil || !free {
		t.Errorf("Stop() = %v, disk free = %v, %v, want nil, true", err, free, freeErr)
	}
}

// failedLooks fails the next looks at a process's command line, every look where looks is below zero, and the real
// read takes over after them.
func failedLooks(t *testing.T, looks int) {
	t.Helper()
	read := procArgs
	t.Cleanup(func() { procArgs = read })
	procArgs = func(pid int) ([]byte, error) {
		// Fail the look while failed looks remain
		if looks != 0 {
			looks--
			return nil, unix.EINVAL
		}
		return read(pid)
	}
}

// A look at the VM's process that fails leaves a process that runs and holds the VM's disk as running, its record kept.
func TestVZAFailedLookLeavesTheVMRunning(t *testing.T) {
	dir := aVM(t)
	aVMProcess(t, dir, true)
	held(t, filepath.Join(dir, diskFile))
	failedLooks(t, -1)

	got, err := VZ{}.Status(t.Context(), fixture.VMName)

	// Require the VM read as running
	if err != nil || got != "Running" {
		t.Errorf("Status() = %q, %v, want Running", got, err)
	}
	// Require the record kept
	if _, err := os.Stat(filepath.Join(dir, pidFile)); err != nil {
		t.Errorf("the VM's record after a failed look = %v, want it kept", err)
	}
}

// A look that fails at a process that is gone reads it as gone, the same as a look that reads it.
func TestVZAFailedLookAtAProcessThatIsGoneReadsAsStopped(t *testing.T) {
	dir := aVM(t)
	cmd, ended := aVMProcess(t, dir, true)
	_ = cmd.Process.Kill()
	<-ended
	failedLooks(t, -1)

	got, err := VZ{}.Status(t.Context(), fixture.VMName)

	// Require the VM read as stopped
	if err != nil || got != "Stopped" {
		t.Errorf("Status() = %q, %v, want Stopped", got, err)
	}
}

// Stop asks the VM's process to end past a look at it that fails, and ends it there.
func TestVZStopEndsTheVMPastAFailedLook(t *testing.T) {
	dir := aVM(t)
	_, ended := aVMProcess(t, dir, true)
	letGo := held(t, filepath.Join(dir, diskFile))
	// Let go of the disk once the process ends, as the framework does
	go func() {
		<-ended
		letGo()
	}()
	failedLooks(t, 1)

	err := VZ{grace: time.Minute, settle: time.Minute}.Stop(t.Context(), fixture.VMName)

	_, left := os.Stat(filepath.Join(dir, pidFile))
	// Require the process ended
	select {
	case <-ended:
	case <-time.After(time.Minute):
		t.Errorf("Stop() left the VM's process running")
	}
	// Require the record removed
	if err != nil || !errors.Is(left, fs.ErrNotExist) {
		t.Errorf("Stop() = %v, record %v, want a clean stop and the record removed", err, left)
	}
}

// A look that fails at a process of another user reads it as gone, since a process this user may not signal is never
// the VM this user started.
func TestVZAFailedLookAtAnotherUsersProcessReadsAsStopped(t *testing.T) {
	// Skip where the tests run as root, which may signal every process
	if os.Geteuid() == 0 {
		t.Skip("root may signal every process")
	}
	dir := aVM(t)
	launchd := 1
	_ = os.WriteFile(filepath.Join(dir, pidFile), []byte(strconv.Itoa(launchd)), 0o600)
	failedLooks(t, -1)

	got, err := VZ{}.Status(t.Context(), fixture.VMName)

	// Require the VM read as stopped
	if err != nil || got != "Stopped" {
		t.Errorf("Status() = %q, %v, want Stopped", got, err)
	}
}

// signals records every signal Stop sends, and sends none of them.
func signals(t *testing.T) *[]unix.Signal {
	t.Helper()
	send := signal
	t.Cleanup(func() { signal = send })
	var sent []unix.Signal
	signal = func(_ int, sig unix.Signal) error {
		sent = append(sent, sig)
		return nil
	}
	return &sent
}

// A look that fails at a process of this user while the VM's disks stay free reads it as a process that took the
// number of a VM that is gone, so Stop leaves it alone.
func TestVZStopLeavesAProcessThatTookTheNumberOfAVMThatIsGone(t *testing.T) {
	dir := aVM(t)
	aVMProcess(t, dir, true)
	failedLooks(t, -1)
	sent := signals(t)

	err := VZ{grace: time.Minute, settle: time.Minute}.Stop(t.Context(), fixture.VMName)

	// Require a clean stop that signals no process
	if err != nil || len(*sent) > 0 {
		t.Errorf("Stop() = %v, sent %v, want a clean stop that sends no signal", err, *sent)
	}
}
