package vm_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/capture"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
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

// The VM's engine notes the proxy's CA it takes its trust from as it starts, in a folder that lives as long as the
// engine runs, through the image's command that reads the CA.
func TestTheImagesEngineNotesTheCAItStartsWith(t *testing.T) {
	got := systemd(t, "system/docker.service.d", "override.conf")

	// Require the engine's folder and the note the engine writes into it as it starts
	for _, want := range []string{"\nRuntimeDirectory=o3s-engine\n", "\nExecStartPre=/usr/local/bin/" + vm.EngineCA + " record\n"} {
		// Report a line the drop-in lacks
		if !strings.Contains(got, want) {
			t.Errorf("docker.service.d/override.conf lacks %q:\n%s", want, got)
		}
	}
}

// engineCA runs the image's command that reads the proxy's CA with the verb, over the trust store's bundle and the
// engine's note in the folder, and hands back its exit code.
func engineCA(t *testing.T, dir, verb string) int {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sh", filepath.Join("..", "..", "images", "vm", "rootfs", "usr", "local", "bin", vm.EngineCA), verb) //nolint:gosec // the test runs the image's own command with its fixed verbs
	cmd.Env = append(os.Environ(), "O3S_ENGINE_BUNDLE="+filepath.Join(dir, "ca-certificates.crt"), "O3S_ENGINE_NOTE="+filepath.Join(dir, "ca.sum"))
	err := cmd.Run()
	// Read the code of a command that ran to its end
	if e, ok := errors.AsType[*exec.ExitError](err); ok {
		return e.ExitCode()
	}
	// Stop when the command fails to run
	if err != nil {
		t.Fatalf("%s %s = %v", vm.EngineCA, verb, err)
	}
	return 0
}

// The engine's note names the trust store's bundle it started with, the one it reads its roots from, none where the
// store holds no bundle, and the bundle reads as stale once it differs from the note. A CA installed while its bundle
// is yet to be rebuilt leaves the note standing, and an engine yet to note one takes the bundle as it starts.
func TestTheImagesEngineCAReadsStaleOnceTheBundleChanges(t *testing.T) {
	// Leave the script to a system with a shell
	if runtime.GOOS == "windows" {
		t.Skip("the image's commands run in the Linux guest")
	}
	old, changed := sha256.Sum256([]byte(fixture.Reply)), sha256.Sum256([]byte(fixture.Message))
	oldSum, changedSum := hex.EncodeToString(old[:])+"\n", hex.EncodeToString(changed[:])+"\n"
	tests := map[string]struct {
		note, bundle, installed string
		record                  string
		stale                   bool
	}{
		"no bundle":                    {record: "none\n"},
		"the bundle it took":           {note: oldSum, bundle: fixture.Reply, record: oldSum},
		"a bundle that changed":        {note: oldSum, bundle: fixture.Message, record: changedSum, stale: true},
		"a CA whose bundle is not yet": {note: oldSum, bundle: fixture.Reply, installed: fixture.Message, record: oldSum},
		"no note":                      {bundle: fixture.Reply, record: oldSum},
	}
	// Check each state of the bundle and the note on its own
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			// Lay out each file the state holds
			for file, data := range map[string]string{"ca-certificates.crt": tt.bundle, "ca.sum": tt.note, "o3s-proxy-ca.crt": tt.installed} {
				// Leave out a file the state lacks
				if data != "" {
					_ = os.WriteFile(filepath.Join(dir, file), []byte(data), 0o600)
				}
			}

			stale := engineCA(t, dir, "stale") == 0
			code := engineCA(t, dir, "record")
			got, err := os.ReadFile(filepath.Join(dir, "ca.sum"))

			// Require the staleness the state calls for, and a note of the bundle as it stands
			if stale != tt.stale || code != 0 || err != nil || string(got) != tt.record {
				t.Errorf("stale = %t, record = %d writing %q, %v, want %t and 0 writing %q", stale, code, got, err, tt.stale, tt.record)
			}
		})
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
