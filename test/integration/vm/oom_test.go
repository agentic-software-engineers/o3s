//go:build integration && linux

package vm_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/oom"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// learnWithin is how long after a kill the host may take to learn of it.
const learnWithin = 5 * time.Second

// The memory limit the hog runs under, and the memory it fills once and lets go, far above the limit and far below the
// VM's memory, so the hog ends either way.
const (
	hogLimit = "64M"
	hogFill  = "1 << 30"
)

// live is a VM's shell that tells the test once the guest's watch streams its first line, which it writes once it runs.
type live struct {
	vm.Shell
	once    sync.Once
	running chan struct{}
}

// Exec runs the command in the VM, telling the test at the first line it streams.
func (l *live) Exec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error {
	return l.Shell.Exec(ctx, name, in, firstLine{out: out, seen: func() { l.once.Do(func() { close(l.running) }) }}, errOut, args...)
}

// firstLine is a stream that calls seen at its first write.
type firstLine struct {
	out  io.Writer
	seen func()
}

// Write passes the stream on and calls seen.
func (f firstLine) Write(p []byte) (int, error) {
	f.seen()
	return f.out.Write(p)
}

// lockedLog is a log the test reads while the host writes to it.
type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write adds to the log.
func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

// String reads the log so far.
func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// The host learns of an out-of-memory kill in the VM within seconds: a memory hog under a memory limit ends in the
// kernel's killer, and the host, following the guest's watch through the VM's shell, logs it as a warning.
func TestTheHostLearnsOfAGuestOOMKill(t *testing.T) {
	// Skip a run that leaves the base image unnamed
	if os.Getenv("O3S_VM_IMAGE") == "" {
		t.Skip("set O3S_VM_IMAGE to a packed base image to run the VM")
	}
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	d := vm.CloudHypervisor{Proxy: anO3s(t)}
	name := fixture.VMName
	m := vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}
	t.Cleanup(func() { _ = d.Delete(context.Background(), name) })
	// Stop when the VM fails to be created
	if err := d.Create(t.Context(), m); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	started(t, d, name)
	var log lockedLog
	logged := oom.Log(slog.New(slog.NewJSONHandler(&log, nil)))
	kills := make(chan oom.Kill, 4)
	shell := &live{Shell: d, running: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		<-done
	})
	go func() {
		defer close(done)
		vm.FollowOOM(ctx, shell, name, func(k oom.Kill) {
			logged(k)
			kills <- k
		})
	}()
	// Wait for the guest's watch to run, or stop once the wait runs out
	select {
	case <-shell.running:
	case <-time.After(time.Minute):
		t.Fatal("the guest's watch is yet to run after a minute")
	}

	hog, hogErr := guest(t, d, name, "sudo", "systemd-run", "--wait", "--quiet", "-p", "MemoryMax="+hogLimit, "-p", "MemorySwapMax=0", "python3", "-c", "b'x' * ("+hogFill+")")
	ended := time.Now()
	var got oom.Kill
	// Take the kill, or note that it stayed away
	select {
	case got = <-kills:
	case <-time.After(learnWithin):
	}
	took := time.Since(ended)

	want := `"level":"WARN","msg":"out-of-memory kill outside the cage","cgroup":"system.slice","cause":"elsewhere","processes":1`
	// Require the hog's kill in the host's log within seconds of its end
	if got.Count == 0 || !strings.Contains(log.String(), want) {
		t.Errorf("after the hog (%v, %s) the host logged within %s:\n%s\nwant a line with %s", hogErr, hog, learnWithin, log.String(), want)
	}
	t.Logf("learned of the kill %s after the hog ended", took.Round(time.Millisecond))
}
