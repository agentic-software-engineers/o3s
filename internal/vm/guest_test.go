package vm_test

import (
	"os"
	"path/filepath"
	"strconv"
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

// The VM's image offers a host job its sockets from the guest's o3s, carried to the job's services on the host, in
// the folder the job's transport names, from the image's first boot on.
func TestTheImageForwardsAJobsSocketsFromTheGuestsO3s(t *testing.T) {
	got := unit(t, "o3s-job-forward.service")
	provision, err := os.ReadFile(filepath.Join("..", "..", "images", "vm", "provision.sh"))

	want := "ExecStart=" + vm.GuestO3S + " host forward --job " + paths.GuestJobSockets + "\n"
	// Require the job's forward run by the guest's o3s into the job's folder
	if !strings.Contains(got, "\n"+want) || !strings.Contains(got, "\nRuntimeDirectory="+filepath.Base(paths.GuestJobSockets)+"\n") {
		t.Errorf("o3s-job-forward.service lacks %q in its own folder:\n%s", want, got)
	}
	// Require the provisioning to start the forward at boot
	if err != nil || !strings.Contains(string(provision), " o3s-job-forward.service ") {
		t.Errorf("provision.sh = %v, leaves o3s-job-forward.service off", err)
	}
}

// The VM's image keeps the folders host jobs share into the VM on the data disk, for the guest's user to write.
func TestTheImageKeepsTheJobsSharesOnTheDataDisk(t *testing.T) {
	got := unit(t, "o3s-data.service")

	want := "-o ubuntu -g ubuntu " + paths.GuestJobShares + "\n"
	// Require the shares' folder made for the guest's user
	if !strings.Contains(got, want) {
		t.Errorf("o3s-data.service lacks %q:\n%s", want, got)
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

// The VM's image follows the host's clock with the o3s the host runs inside the VM, with the right to set the clock
// alone.
func TestTheImageFollowsTheHostsClockWithTheGuestsO3s(t *testing.T) {
	got := unit(t, "o3s-clock.service")

	want := []string{"ExecStart=" + vm.GuestO3S + " host clock\n", "AmbientCapabilities=CAP_SYS_TIME\n", "CapabilityBoundingSet=CAP_SYS_TIME\n"}
	// Require the clock run by the guest's o3s, with the right to set the clock alone
	for _, w := range want {
		// Report a line the unit lacks
		if !strings.Contains(got, "\n"+w) {
			t.Errorf("o3s-clock.service lacks %q:\n%s", w, got)
		}
	}
}

// The VM's image makes the link the capture's rules take every outbound flow by, under the name the rules know it by.
func TestTheImageMakesTheCapturesLink(t *testing.T) {
	want := "\nName=" + capture.Link + "\n"
	// Require the link made and configured under the capture's name
	for _, name := range []string{"10-o3s-capture.netdev", "10-o3s-capture.network"} {
		// Report a file that lacks the capture's name
		if got := systemd(t, "network", name); !strings.Contains(got, want) {
			t.Errorf("%s lacks %q:\n%s", name, want, got)
		}
	}
}

// The image turns the datagrams the capture marks back in through loopback, under the capture's mark and table.
func TestTheImageRoutesTheCapturesMarkLocally(t *testing.T) {
	got := systemd(t, "network", "10-o3s-capture.network")

	want := []string{
		"[RoutingPolicyRule]\nFirewallMark=" + strconv.Itoa(capture.Mark) + "\nTable=" + strconv.Itoa(capture.Table) + "\n",
		"[Route]\nType=local\nDestination=0.0.0.0/0\nTable=" + strconv.Itoa(capture.Table) + "\n",
	}
	// Require the rule and the local route under the capture's mark and table
	for _, w := range want {
		// Report a line the file lacks
		if !strings.Contains(got, w) {
			t.Errorf("10-o3s-capture.network lacks %q:\n%s", w, got)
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
	t.Setenv("USERPROFILE", vm.GuestHome)
	t.Setenv("XDG_STATE_HOME", "")

	// Require the guest's folder of the proxy's CA where its o3s keeps it
	if got := filepath.ToSlash(paths.Proxy()); got != vm.GuestProxy {
		t.Errorf("the guest's o3s keeps the proxy's CA in %s, want %s", got, vm.GuestProxy)
	}
}

// The VM's image installs the proxy's CA the guest's o3s receives into the system's trust store, through the unit the
// receive starts.
func TestTheImageInstallsTheProxysCAIntoTheTrustStore(t *testing.T) {
	got := unit(t, vm.TrustUnit)
	cert := filepath.ToSlash(host.CertFile(vm.GuestProxy))

	// Require the unit to take the received certificate into the store and rebuild the store's bundle
	for _, want := range []string{"ConditionPathExists=" + cert + "\n", cert + " /usr/local/share/ca-certificates/", "update-ca-certificates"} {
		// Report a line the unit lacks
		if !strings.Contains(got, want) {
			t.Errorf("%s lacks %q:\n%s", vm.TrustUnit, want, got)
		}
	}
}

// The VM says it is up with its engine running, apart from the load of the stack's images, which the guest's o3s waits
// for by the unit it names before it starts the stack.
func TestTheVMSaysItIsUpApartFromTheStacksImages(t *testing.T) {
	ready, images := unit(t, "o3s-ready.service"), unit(t, vm.ImagesUnit)

	// Require the ready line to wait for the engine alone
	if !strings.Contains(ready, "docker.service") || strings.Contains(ready, vm.ImagesUnit) {
		t.Errorf("o3s-ready.service = \n%s\nwant it after docker.service and apart from %s", ready, vm.ImagesUnit)
	}
	// Require a start of the unit to last until the images are in the engine's store
	for _, want := range []string{"Type=oneshot\n", "ExecStart=/usr/bin/docker load "} {
		// Report a line the unit lacks
		if !strings.Contains(images, want) {
			t.Errorf("%s lacks %q:\n%s", vm.ImagesUnit, want, images)
		}
	}
}

// The VM's image gives every command the host runs in the VM the variables the cage's tools read the trust store by,
// from the one list the cage keeps.
func TestTheImageGivesEveryCommandTheCagesTrustVariables(t *testing.T) {
	provision, err := os.ReadFile(filepath.Join("..", "..", "images", "vm", "provision.sh"))
	build, buildErr := os.ReadFile(filepath.Join("..", "..", "images", "vm", "build.sh"))

	// Require the build to carry the cage's list and the provisioning to hand it to every login
	if want := "internal/home/stack/trust.env"; buildErr != nil || !strings.Contains(string(build), want) {
		t.Errorf("build.sh = %v, lacks %q", buildErr, want)
	}
	// Require the provisioning to append the list to every login's environment
	if want := `"${payload}/trust.env" >> /etc/environment`; err != nil || !strings.Contains(string(provision), want) {
		t.Errorf("provision.sh = %v, lacks %q", err, want)
	}
}

// The VM's image writes the kernel's console to the virtio console the Virtualization framework logs, ahead of the
// serial port the other hypervisors log, so every driver's console log shows the boot.
func TestTheImageWritesTheKernelsConsoleToTheVirtioConsole(t *testing.T) {
	grub, err := os.ReadFile(filepath.Join("..", "..", "images", "vm", "rootfs", "etc", "default", "grub.d", "90-o3s.cfg"))
	provision, provisionErr := os.ReadFile(filepath.Join("..", "..", "images", "vm", "provision.sh"))

	// Require the virtio console first on the kernel's command line and the provisioning to write it into the boot
	if want := `GRUB_CMDLINE_LINUX="console=hvc0 ${GRUB_CMDLINE_LINUX}"`; err != nil || !strings.Contains(string(grub), want) {
		t.Errorf("90-o3s.cfg = %v, lacks %q", err, want)
	}
	if want := "\nupdate-grub\n"; provisionErr != nil || !strings.Contains(string(provision), want) {
		t.Errorf("provision.sh = %v, lacks %q", provisionErr, want)
	}
}
