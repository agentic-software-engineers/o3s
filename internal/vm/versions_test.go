package vm

import (
	"bytes"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/google/go-cmp/cmp"
)

// The template comes out with every pinned release filled in.
func TestTemplateFillsEveryPinnedRelease(t *testing.T) {
	got, err := Template()

	// Require a template free of the places that name a release
	if err != nil || bytes.Contains(got, []byte("@@")) {
		t.Errorf("Template() = %v, holds a place still unfilled %v", err, bytes.Contains(got, []byte("@@")))
	}
}

// The readiness probe checks the guest once per try and leaves the repeats to the VM manager.
func TestProbeChecksTheGuestOncePerTry(t *testing.T) {
	machine, err := Template()
	// Stop when the template fails to fill
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}

	_, probes, _ := strings.Cut(strings.ReplaceAll(string(machine), "\r\n", "\n"), "\nprobes:\n")

	golden.RequireEqual(t, "probes:\n"+probes)
}

// The template writes every guest file each VM carries, with the file's content.
func TestTemplateCarriesEveryGuestFile(t *testing.T) {
	machine, err := Template()

	// Require the template to fill
	if err != nil {
		t.Fatalf("Template() = %v, want a filled template", err)
	}
	// Require each file under rootfs at its path in the guest, with its content
	walkErr := fs.WalkDir(os.DirFS("rootfs"), ".", func(name string, d fs.DirEntry, err error) error {
		// Hand a failed walk on, and pass the folders by
		if err != nil || d.IsDir() {
			return err
		}
		want, err := os.ReadFile(filepath.Join("rootfs", name))
		// Hand a file that fails to read on
		if err != nil {
			return err
		}
		got, found := dataEntry(machine, "/"+name)
		// Report a file the template lacks or holds with other content
		if diff := cmp.Diff(strings.ReplaceAll(string(want), "\r\n", "\n"), got); !found || diff != "" {
			t.Errorf("Template() writes /%s %v (-want +got):\n%s", name, found, diff)
		}
		return nil
	})
	// Require a walk through every file
	if walkErr != nil {
		t.Errorf("walk rootfs = %v, want every file read", walkErr)
	}
}

// The runtime's filesystem service starts again when a start of it fails, with the runtime waiting for it.
func TestRuntimeFilesystemStartsAgainWhenAStartFails(t *testing.T) {
	machine, err := Template()

	got, found := dataEntry(machine, "/etc/systemd/system/sysbox-fs.service.d/restart.conf")

	want := "# Start the service again when a start of it fails, while the runtime waits for it\n" +
		"[Service]\nRestart=on-failure\nRestartMode=direct\nRestartSec=1\n"
	// Require a drop-in that restarts the service on failure without failing the runtime
	if diff := cmp.Diff(want, got); err != nil || !found || diff != "" {
		t.Errorf("Template() = %v, holds the drop-in %v (-want +got):\n%s", err, found, diff)
	}
}

// dataEntry reads the content the template writes to path, from the data entry that names it.
func dataEntry(machine []byte, path string) (string, bool) {
	_, rest, found := strings.Cut(strings.ReplaceAll(string(machine), "\r\n", "\n"), "    path: "+path+"\n    content: |\n")
	var content strings.Builder
	// Keep the lines of the content block, which sit deeper than the next entry
	for line := range strings.SplitSeq(rest, "\n") {
		// Stop at the first line past the block
		if !strings.HasPrefix(line, "      ") && line != "" {
			break
		}
		content.WriteString(strings.TrimPrefix(line, "      ") + "\n")
	}
	return strings.TrimRight(content.String(), "\n") + "\n", found
}

// The pinned releases read past comments and blank lines.
func TestVersionsReadPastCommentsAndBlankLines(t *testing.T) {
	got := Versions()

	// Require every release the template names, each with a value
	for _, name := range []string{"UBUNTU_IMAGE_AMD64", "UBUNTU_IMAGE_AMD64_SHA256", "DOCKER_VERSION", "SYSBOX_VERSION"} {
		// Report a release that lacks a value
		if got[name] == "" {
			t.Errorf("Versions()[%q] is empty, want its pinned value", name)
		}
	}
}

// The pins name the cloud image, the container engine, the runtime and the hypervisor, each with its checksum.
func TestVersionsPinTheImagesBuildingBlocks(t *testing.T) {
	got := slices.Sorted(maps.Keys(Versions()))

	want := []string{
		"CLOUD_HYPERVISOR_AMD64",
		"CLOUD_HYPERVISOR_AMD64_SHA256",
		"CLOUD_HYPERVISOR_ARM64",
		"CLOUD_HYPERVISOR_ARM64_SHA256",
		"CLOUD_HYPERVISOR_FIRMWARE_AMD64",
		"CLOUD_HYPERVISOR_FIRMWARE_AMD64_SHA256",
		"CLOUD_HYPERVISOR_FIRMWARE_ARM64",
		"CLOUD_HYPERVISOR_FIRMWARE_ARM64_SHA256",
		"DOCKER_INSTALL_SHA256",
		"DOCKER_INSTALL_URL",
		"DOCKER_VERSION",
		"SYSBOX_AMD64_SHA256",
		"SYSBOX_ARM64_SHA256",
		"SYSBOX_VERSION",
		"UBUNTU_IMAGE_AMD64",
		"UBUNTU_IMAGE_AMD64_SHA256",
		"UBUNTU_IMAGE_ARM64",
		"UBUNTU_IMAGE_ARM64_SHA256",
	}
	// Require the whole set of pins
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Versions() names (-want +got):\n%s", diff)
	}
}

// A place that names a release the pins lack is turned away by name.
func TestFillNamesAReleaseThePinsLack(t *testing.T) {
	got, err := fill([]byte("version @@KNOWN@@ and @@UNKNOWN@@"), map[string]string{"KNOWN": "1.0"})

	// Require the unknown name in the failure and no template
	if err == nil || got != nil || !bytes.Contains([]byte(err.Error()), []byte("UNKNOWN")) {
		t.Errorf("fill() = %q, %v, want a failure naming UNKNOWN", got, err)
	}
}

// Each place takes the value of the release it names.
func TestFillPutsEachReleaseInItsPlace(t *testing.T) {
	got, err := fill([]byte("a @@ONE@@ b @@TWO@@"), map[string]string{"ONE": "1", "TWO": "2"})

	// Require both values in their places
	if diff := cmp.Diff("a 1 b 2", string(got)); err != nil || diff != "" {
		t.Errorf("fill() = %v (-want +got):\n%s", err, diff)
	}
}
