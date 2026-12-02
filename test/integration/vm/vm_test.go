//go:build integration && linux

// Package vm_test boots a home's VM in the real hypervisor, from the base image the run names.
package vm_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// guestUser is the user the base image gives SSH to.
const guestUser = "ubuntu"

// readyTimeout is how long a VM may take from its start to its ready line.
const readyTimeout = 10 * time.Minute

// aKey writes an SSH key pair for the VM's user and hands back the private key's path and the public key.
func aKey(t *testing.T) (string, string) {
	t.Helper()
	private := filepath.Join(t.TempDir(), "key")
	// Stop when the key fails to appear
	if out, err := exec.CommandContext(t.Context(), "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", private).CombinedOutput(); err != nil {
		t.Fatalf("Setup: ssh-keygen = %v\n%s", err, out)
	}
	public, _ := os.ReadFile(private + ".pub")
	return private, strings.TrimSpace(string(public))
}

// listenReady listens where the VM's vsock device carries the guest's connection to the ready port, and hands back a
// channel that receives the line the guest sends there.
func listenReady(t *testing.T, v relay.VsockHost) <-chan string {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "unix", fmt.Sprintf("%s_%d", v.Socket, vm.ReadyPort))
	// Stop when the socket fails to appear
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	line := make(chan string, 1)
	go func() {
		defer l.Close()
		c, err := l.Accept()
		// Hand on an empty line where the listener closes first
		if err != nil {
			line <- ""
			return
		}
		defer c.Close()
		got, _ := bufio.NewReader(c).ReadString('\n')
		line <- strings.TrimSpace(got)
	}()
	return line
}

// startReady starts the VM and waits for its ready line, and hands back how long that took.
func startReady(t *testing.T, d vm.Driver, name string) time.Duration {
	t.Helper()
	ready := listenReady(t, d.Vsock(name))
	start := time.Now()
	// Stop when the VM fails to start
	if err := d.Start(t.Context(), name); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	// Wait for the ready line or the time to run out
	select {
	case got := <-ready:
		// Stop when the line differs
		if got != "ready" {
			t.Fatalf("ready line = %q, want ready", got)
		}
	case <-time.After(readyTimeout):
		t.Fatalf("the ready line is yet to arrive after %s", readyTimeout)
	}
	return time.Since(start)
}

// guest runs a command in the VM over SSH, which reaches the guest through the vsock device's handshake.
func guest(ctx context.Context, v relay.VsockHost, key string, args ...string) (string, error) {
	proxy := fmt.Sprintf(`sh -c '{ printf "CONNECT 22\n"; cat; } | socat - UNIX-CONNECT:%s'`, v.Socket)
	ssh := append([]string{"-i", key, "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR", "-o", "ProxyCommand=" + proxy, guestUser + "@" + fixture.VMName}, args...)
	out, err := exec.CommandContext(ctx, "ssh", ssh...).CombinedOutput()
	return string(out), err
}

// A VM boots with vsock as its one link, tells the host it is up, stops, boots again and goes with every file it had.
func TestAVMLivesThroughItsLifeWithVsockAlone(t *testing.T) {
	// Skip a run that leaves the base image unnamed
	if os.Getenv("O3S_VM_IMAGE") == "" {
		t.Skip("set O3S_VM_IMAGE to a packed base image to run the VM")
	}
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	key, public := aKey(t)
	d := vm.CloudHypervisor{}
	name := fixture.VMName
	m := vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Key: public}
	t.Cleanup(func() { _ = d.Delete(context.Background(), name) })
	created := time.Now()
	// Stop when the VM fails to be created
	if err := d.Create(t.Context(), m); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	t.Logf("create: %s", time.Since(created).Round(time.Second))

	t.Logf("start to ready: %s", startReady(t, d, name).Round(time.Second))
	running, _ := d.Status(t.Context(), name)
	links, linkErr := guest(t.Context(), d.Vsock(name), key, "ip -o link && ls -d /sys/class/net/*/device 2>/dev/null || true")
	stopped := time.Now()
	stopErr := d.Stop(t.Context(), name)
	t.Logf("stop: %s", time.Since(stopped).Round(time.Second))
	after, _ := d.Status(t.Context(), name)
	t.Logf("start again to ready: %s", startReady(t, d, name).Round(time.Second))
	again, _ := d.Status(t.Context(), name)
	deleted := time.Now()
	deleteErr := d.Delete(t.Context(), name)
	t.Logf("delete: %s", time.Since(deleted).Round(time.Second))
	gone, _ := d.Status(t.Context(), name)
	_, left := os.Stat(filepath.Join(paths.VMs(), name))

	// Require the VM read as running, stopped, running again and absent, in turn
	if got := []string{running, after, again, gone}; strings.Join(got, " ") != "Running Stopped Running Absent" || stopErr != nil || deleteErr != nil {
		t.Errorf("Status through the VM's life = %v, Stop() = %v, Delete() = %v, want Running Stopped Running Absent", got, stopErr, deleteErr)
	}
	// Require loopback among the guest's links, every one of them virtual
	if linkErr != nil || !strings.Contains(links, ": lo:") || strings.Contains(links, "/device") {
		t.Errorf("links in the guest = %v\n%s\nwant loopback and virtual links alone", linkErr, links)
	}
	// Require the VM's folder gone
	if !errors.Is(left, fs.ErrNotExist) {
		t.Errorf("the VM's folder after Delete() = %v, want it gone", left)
	}
}
