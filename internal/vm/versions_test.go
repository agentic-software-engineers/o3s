package vm

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// The runtime's filesystem service starts again when a start of it fails, with the runtime waiting for it.
func TestRuntimeFilesystemStartsAgainWhenAStartFails(t *testing.T) {
	got, err := os.ReadFile(filepath.Join("rootfs", "etc", "systemd", "system", "sysbox-fs.service.d", "restart.conf"))

	want := "# Start the service again when a start of it fails, while the runtime waits for it\n" +
		"[Service]\nRestart=on-failure\nRestartMode=direct\nRestartSec=1\n"
	// Require a drop-in that restarts the service on failure without failing the runtime
	if diff := cmp.Diff(want, strings.ReplaceAll(string(got), "\r\n", "\n")); err != nil || diff != "" {
		t.Errorf("read drop-in = %v (-want +got):\n%s", err, diff)
	}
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

// The pins name the cloud image, the archive's snapshot, the container engine, the runtime and the hypervisor, each
// with its checksum.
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
		"UBUNTU_SNAPSHOT",
	}
	// Require the whole set of pins
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Versions() names (-want +got):\n%s", diff)
	}
}
