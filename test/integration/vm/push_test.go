//go:build integration && linux

package vm_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homeview"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/internal/vm/vmtest"
)

// guestO3s is where the test puts this o3s inside the VM, in place of the one the image installs.
const guestO3s = "/tmp/o3s"

// aHostHome lays out a home on the host with its list of filled secrets, and the proxy's CA beside it, and hands back
// the home's folder and the certificate's path.
func aHostHome(t *testing.T) (string, string) {
	t.Helper()
	dir, proxy := t.TempDir(), t.TempDir()
	_, initErr := home.Init(dir)
	listErr := os.WriteFile(filepath.Join(dir, secrets.FilledFile), []byte(fixture.Secret+"="+fixture.SecretMarker+"\n"), 0o600)
	_, caErr := host.CA(proxy)
	// Stop when the home, its list or the CA fail to appear
	if err := errors.Join(initErr, listErr, caErr); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return dir, host.CertFile(proxy)
}

// withThisO3s puts this o3s into the VM through its shell, so the VM receives with the code under test.
func withThisO3s(t *testing.T, d vm.Driver, name, o3s string) {
	t.Helper()
	bin, err := os.ReadFile(o3s)
	// Stop when the binary fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the binary fails to reach the VM
	if err := d.Exec(t.Context(), name, bytes.NewReader(bin), os.Stderr, os.Stderr, "sh", "-c", "cat > "+guestO3s+" && chmod +x "+guestO3s); err != nil {
		t.Fatalf("Setup: copy o3s into the VM = %v", err)
	}
}

// inTheGuest names a path o3s keeps below the user's home folder as the VM's user holds it, below the guest's home.
func inTheGuest(t *testing.T, p string) string {
	t.Helper()
	home, err := os.UserHomeDir()
	rel, relErr := filepath.Rel(home, p)
	// Stop when the path lies outside the user's home folder
	if err := errors.Join(err, relErr); err != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("Setup: %s below the home folder = %q, %v", p, rel, err)
	}
	return path.Join(vm.GuestHome, filepath.ToSlash(rel))
}

// A home's files reach its VM through the driver's shell, which holds the contract its fake keeps: the home's folder,
// the proxy's certificate and the list of filled secrets land where the VM's stack reads them, the VM records the home as one its host
// owns, and a change on the host reaches the VM on the next push.
func TestAHomesFilesReachItsVM(t *testing.T) {
	// Skip a run that leaves the base image unnamed
	if os.Getenv("O3S_VM_IMAGE") == "" {
		t.Skip("set O3S_VM_IMAGE to a packed base image to run the VM")
	}
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	t.Setenv("XDG_STATE_HOME", "")
	o3s := anO3s(t)
	d := vm.CloudHypervisor{Proxy: o3s}
	name := fixture.VMName
	t.Cleanup(func() { _ = d.Delete(context.Background(), name) })
	// Stop when the VM fails to be created
	if err := d.Create(t.Context(), vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	started(t, d, name)
	withThisO3s(t, d, name, o3s)
	dir, cert := aHostHome(t)
	receive := []string{guestO3s, "home", "receive", fixture.HomeName}
	guestCert, guestRecord := inTheGuest(t, host.CertFile(paths.Proxy())), inTheGuest(t, filepath.Join(paths.Home(fixture.HomeName), "home.json"))

	t.Run("the driver's shell keeps the fake's contract", func(t *testing.T) {
		vmtest.ExecContract(t, d, name)
	})

	t.Run("a pushed home lands where the VM's stack reads it", func(t *testing.T) {
		err := homeview.Push(t.Context(), d, name, receive, dir, cert)

		settings, _ := os.ReadFile(filepath.Join(dir, "o3s.json"))
		crt, _ := os.ReadFile(cert)
		got, gotErr := guest(t, d, name, "cat", homeFolder+"/o3s.json")
		gotCert, certErr := guest(t, d, name, "cat", guestCert)
		list, listErr := guest(t, d, name, "cat", path.Join(homeFolder, secrets.FilledFile))
		record, recordErr := guest(t, d, name, "cat", guestRecord)
		// Require the home's settings and the certificate in the VM
		if err != nil || gotErr != nil || got != string(settings) || certErr != nil || gotCert != string(crt) {
			t.Errorf("Push() = %v, o3s.json in the VM = %q, %v, ca.crt %v, want the host's", err, got, gotErr, certErr)
		}
		// Require the host's list of filled secrets with each secret's marker
		if want := fixture.Secret + "=" + fixture.SecretMarker + "\n"; listErr != nil || list != want {
			t.Errorf("list in the VM = %q, %v, want %q", list, listErr, want)
		}
		// Require the home recorded as one its host owns
		if recordErr != nil || !strings.Contains(record, `"guest": true`) {
			t.Errorf("the VM's record = %q, %v, want a home from its host", record, recordErr)
		}
	})

	t.Run("a change on the host reaches the VM on the next push", func(t *testing.T) {
		// Stop when the change fails to land on the host
		if err := os.WriteFile(filepath.Join(dir, "o3s.json"), []byte(fixture.Message), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}

		err := homeview.Push(t.Context(), d, name, receive, dir, cert)

		got, readErr := guest(t, d, name, "cat", homeFolder+"/o3s.json")
		// Require the change in the VM
		if err != nil || readErr != nil || got != fixture.Message {
			t.Errorf("Push() = %v, o3s.json in the VM = %q, %v, want %q", err, got, readErr, fixture.Message)
		}
	})
}
