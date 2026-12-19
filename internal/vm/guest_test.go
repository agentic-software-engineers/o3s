package vm_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/capture"
	"github.com/agentic-software-engineers/o3s/internal/host"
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
	b, err := os.ReadFile(filepath.Join("..", "..", "images", "vm", "provision.sh"))

	want := "ln -sf " + vm.GuestO3S + " /usr/local/bin/o3s\n"
	// Require the provisioning to link the guest's o3s onto the path
	if err != nil || !strings.Contains(string(b), "\n"+want) {
		t.Errorf("provision.sh = %v, lacks %q", err, want)
	}
}

// The VM's image keeps the proxy's CA where the guest's o3s receives it with the home.
func TestTheImageNamesTheFolderTheGuestReceivesTheCAIn(t *testing.T) {
	t.Setenv("HOME", vm.GuestHome)
	t.Setenv("XDG_STATE_HOME", "")

	// Require the guest's folder of the proxy's CA where its o3s keeps it
	if got := paths.Proxy(); got != vm.GuestProxy {
		t.Errorf("the guest's o3s keeps the proxy's CA in %s, want %s", got, vm.GuestProxy)
	}
}

// The VM's image has every command the host runs in the VM trust the proxy's CA, so its tools reach a host whose
// traffic the proxy opens.
func TestTheImageTrustsTheProxysCAForEveryCommand(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "images", "vm", "provision.sh"))

	// Require each variable that adds the proxy's CA to a client's trust
	for _, want := range []string{
		"NODE_EXTRA_CA_CERTS=" + host.CertFile(vm.GuestProxy) + "\n",
		"SSL_CERT_DIR=/etc/ssl/certs:" + vm.GuestProxy + "\n",
	} {
		if err != nil || !strings.Contains(string(b), "\n"+want) {
			t.Errorf("provision.sh = %v, lacks %q", err, want)
		}
	}
}

// The VM's image has its container engine trust the proxy's CA, so its pulls reach a host whose traffic the proxy
// opens.
func TestTheImageTrustsTheProxysCAForTheEngine(t *testing.T) {
	got := systemd(t, "system/docker.service.d", "override.conf")

	want := "Environment=SSL_CERT_DIR=/etc/ssl/certs:" + vm.GuestProxy + "\n"
	// Require the engine's trust to take the proxy's CA
	if !strings.Contains(got, "\n"+want) {
		t.Errorf("docker.service.d/override.conf lacks %q:\n%s", want, got)
	}
}
