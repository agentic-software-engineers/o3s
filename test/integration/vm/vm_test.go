//go:build integration && linux

// Package vm_test boots a home's VM in the real hypervisor, from the base image the run names.
package vm_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// guestUser is the user the base image gives SSH to.
const guestUser = "ubuntu"

// anO3s builds this o3s for the VM's SSH entry to run as its proxy, and hands back its path.
func anO3s(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "o3s")
	// Stop when o3s fails to build
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", path, "github.com/agentic-software-engineers/o3s/cmd/o3s").CombinedOutput(); err != nil {
		t.Fatalf("Setup: go build = %v\n%s", err, out)
	}
	return path
}

// started starts the VM, which returns once the guest says it is up, and hands back how long that took.
func started(t *testing.T, d vm.Driver, name string) time.Duration {
	t.Helper()
	start := time.Now()
	// Stop when the VM fails to come up
	if err := d.Start(t.Context(), name); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	return time.Since(start)
}

// guest runs a command in the VM and hands back what it printed.
func guest(t *testing.T, d vm.Driver, name string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := d.Exec(t.Context(), name, nil, &out, &out, args...)
	return out.String(), err
}

// A VM boots with vsock as its one link, tells the host it is up, runs commands over SSH on vsock against the host key
// the host pinned before its first boot, reaches the listed host through the host's proxy, stops, boots again and goes
// with every file it had.
func TestAVMLivesThroughItsLifeWithVsockAlone(t *testing.T) {
	// Skip a run that leaves the base image unnamed
	if os.Getenv("O3S_VM_IMAGE") == "" {
		t.Skip("set O3S_VM_IMAGE to a packed base image to run the VM")
	}
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	d := vm.CloudHypervisor{Proxy: anO3s(t)}
	name := fixture.VMName
	m := vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk}
	t.Cleanup(func() { _ = d.Delete(context.Background(), name) })
	created := time.Now()
	// Stop when the VM fails to be created
	if err := d.Create(t.Context(), m); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	t.Logf("create: %s", time.Since(created).Round(time.Second))

	stopServing := servingTheCage(t, d.Vsock(name))
	t.Logf("start to ready: %s", started(t, d, name).Round(time.Second))
	running, _ := d.Status(t.Context(), name)
	allowed, allowedErr := throughTheProxy(t, d, name, fixture.Host)
	refused, _ := throughTheProxy(t, d, name, fixture.OtherHost)
	built, builtErr := throughTheBuildProxy(t, d, name, fixture.OtherHost)
	unbuilt, _ := throughTheBuildProxy(t, d, name, fixture.Host)
	missing, dnsErr := resolving(t, d, name, fixture.OtherHost)
	user, userErr := guest(t, d, name, "id", "-un")
	links, linkErr := guest(t, d, name, "sh", "-c", "ip -o link && ls -d /sys/class/net/*/device 2>/dev/null || true")
	stopped := time.Now()
	stopErr := d.Stop(t.Context(), name)
	t.Logf("stop: %s", time.Since(stopped).Round(time.Second))
	after, _ := d.Status(t.Context(), name)
	t.Logf("start again to ready: %s", started(t, d, name).Round(time.Second))
	again, _ := d.Status(t.Context(), name)
	_, againErr := guest(t, d, name, "true")
	allowedAgain, againProxyErr := throughTheProxy(t, d, name, fixture.Host)
	// Let the host's service go before its VM, as a home's host process does
	stopServing()
	deleted := time.Now()
	deleteErr := d.Delete(t.Context(), name)
	t.Logf("delete: %s", time.Since(deleted).Round(time.Second))
	gone, _ := d.Status(t.Context(), name)
	_, left := os.Stat(filepath.Join(paths.VMs(), name))

	// Require the VM read as running, stopped, running again and absent, in turn
	if got := []string{running, after, again, gone}; strings.Join(got, " ") != "Running Stopped Running Absent" || stopErr != nil || deleteErr != nil {
		t.Errorf("Status through the VM's life = %v, Stop() = %v, Delete() = %v, want Running Stopped Running Absent", got, stopErr, deleteErr)
	}
	// Require the guest's user over SSH on vsock, its host key the pinned one before and after a restart
	if userErr != nil || strings.TrimSpace(user) != guestUser || againErr != nil {
		t.Errorf("guest user = %q, %v, after a restart %v, want %s both times", user, userErr, againErr, guestUser)
	}
	// Require loopback among the guest's links, every one of them virtual
	if linkErr != nil || !strings.Contains(links, ": lo:") || strings.Contains(links, "/device") {
		t.Errorf("links in the guest = %v\n%s\nwant loopback and virtual links alone", linkErr, links)
	}
	// Require the cage's way out through the host, to the listed host alone, before and after a restart
	if allowedErr != nil || allowed != fixture.Reply || !strings.Contains(refused, "403") || againProxyErr != nil || allowedAgain != fixture.Reply {
		t.Errorf("through the proxy: listed %q, %v, unlisted %q, listed after a restart %q, %v, want %q, a 403 and %q", allowed, allowedErr, refused, allowedAgain, againProxyErr, fixture.Reply, fixture.Reply)
	}
	// Require the builds' way out through the host, to the builds' host alone
	if builtErr != nil || built != fixture.Reply || !strings.Contains(unbuilt, "403") {
		t.Errorf("through the builds' proxy: their host %q, %v, the cage's host %q, want %q and a 403", built, builtErr, unbuilt, fixture.Reply)
	}
	// Require the host's dns to answer the cage, an unlisted name as missing
	if dnsErr != nil || missing != dnsmessage.RCodeNameError {
		t.Errorf("dns for an unlisted name = %v, %v, want %v", missing, dnsErr, dnsmessage.RCodeNameError)
	}
	// Require the VM's folder gone
	if !errors.Is(left, fs.ErrNotExist) {
		t.Errorf("the VM's folder after Delete() = %v, want it gone", left)
	}
}
