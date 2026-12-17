package vm_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// unit reads one of the image's systemd units.
func unit(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "images", "vm", "rootfs", "etc", "systemd", "system", name))
	// Stop when the unit stays unread
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(b)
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
