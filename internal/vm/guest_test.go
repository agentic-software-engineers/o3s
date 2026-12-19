package vm_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/capture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// systemd reads one of the image's systemd files, by its folder under the image's systemd folder and its name.
func systemd(t *testing.T, folder, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "images", "vm", "rootfs", "etc", "systemd", folder, name))
	// Stop when the file stays unread
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(b)
}

// unit reads one of the image's systemd units.
func unit(t *testing.T, name string) string {
	t.Helper()
	return systemd(t, "system", name)
}

// The VM's image runs the o3s the host runs inside the VM, and offers the cage its sockets where the cage's values
// name them.
func TestTheImageForwardsFromTheGuestsO3s(t *testing.T) {
	got := unit(t, "o3s-forward.service")

	want := "ExecStart=" + vm.GuestO3S + " host forward " + paths.GuestCageSockets + "\n"
	// Require the forward run by the guest's o3s into the cage's folder
	if !strings.Contains(got, "\n"+want) {
		t.Errorf("o3s-forward.service lacks %q:\n%s", want, got)
	}
}

// The VM's image captures its own flows with the o3s the host runs inside the VM.
func TestTheImageCapturesWithTheGuestsO3s(t *testing.T) {
	got := unit(t, "o3s-capture.service")

	want := "ExecStart=" + vm.GuestO3S + " host capture\n"
	// Require the capture run by the guest's o3s
	if !strings.Contains(got, "\n"+want) {
		t.Errorf("o3s-capture.service lacks %q:\n%s", want, got)
	}
}

// The VM's image makes the link the capture's rules take every outbound flow by, under the name the rules know it by.
func TestTheImageMakesTheCapturesLink(t *testing.T) {
	want := "\nName=" + capture.Link + "\n"
	// Require the link made and configured under the capture's name
	for _, name := range []string{"10-o3s-capture.netdev", "10-o3s-capture.network"} {
		if got := systemd(t, "network", name); !strings.Contains(got, want) {
			t.Errorf("%s lacks %q:\n%s", name, want, got)
		}
	}
}

// The VM's image puts the o3s the host runs inside the VM on every command's path, so the cage's hooks and every
// command the host runs there find it.
func TestTheImagePutsTheGuestsO3sOnThePath(t *testing.T) {
	got, err := os.Readlink(filepath.Join("..", "..", "images", "vm", "rootfs", "usr", "local", "bin", "o3s"))

	// Require a link to the guest's o3s, read with forward slashes on every system the repository is checked out on
	if err != nil || filepath.ToSlash(got) != vm.GuestO3S {
		t.Errorf("/usr/local/bin/o3s links to %q, %v, want %s", got, err, vm.GuestO3S)
	}
}
