//go:build integration && linux

package vm_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// The base images a rollback moves between: the run's own image, which O3S_VM_IMAGE names, and the image of the last
// published release, which the rollback goes back to.
const (
	buildImage   = "O3S_VM_IMAGE"
	releaseImage = "O3S_VM_RELEASE_IMAGE"
)

// keptVolume is a named volume of the stack's, which the cage's engine keeps on the data disk.
const keptVolume = "o3s_projects"

// keptKey is a file only root reads in the volume, as the host key a cage's SSH server keeps.
const keptKey = "/kept/ssh_host_ed25519_key"

// inTheCage runs a shell command in a container of the stack's cage image under the cage's runtime, with the kept
// volume mounted.
func inTheCage(command string) []string {
	return []string{"sh", "-c", `docker run --rm --runtime sysbox-runc --user 0 --entrypoint sh -v ` + keptVolume +
		`:/kept "$(sed -n 's/@.*//; /o3s-cage/p' /usr/lib/o3s/images.ref)" -c '` + command + `'`}
}

// engineLines names the container stack's packages an image's package list holds, each with its version.
func engineLines(t *testing.T, image string) string {
	t.Helper()
	list, err := os.ReadFile(strings.TrimSuffix(image, ".raw.zst") + ".packages.txt")
	// Name a list that fails to read
	if err != nil {
		return err.Error()
	}
	var lines []string
	// Keep the engine's, the runtime's and the container daemon's lines
	for line := range strings.SplitSeq(string(list), "\n") {
		// Keep a line of the container stack
		if name, _, _ := strings.Cut(line, "\t"); name == "docker-ce" || name == "containerd.io" || name == "sysbox-ce" {
			lines = append(lines, strings.Join(strings.Fields(line), " "))
		}
	}
	return strings.Join(lines, ", ")
}

// A rollback to the last release's image keeps the home whole: a newer image's engine runs the cage on the data disk,
// the VM goes back to the older image, and the older engine opens the disk with the stores, the runtime, the stack's
// images as loaded, the home's files, the cage's volume with its root-only key and the jobs' shares, the machine
// recording the older image alone.
func TestARollbackToTheReleasesImageKeepsTheHome(t *testing.T) {
	build, release := os.Getenv(buildImage), os.Getenv(releaseImage)
	// Skip a run that leaves either image unnamed
	if build == "" || release == "" {
		t.Skip("set " + buildImage + " and " + releaseImage + " to packed base images to roll the VM back")
	}
	t.Logf("release image: %s", engineLines(t, release))
	t.Logf("build image: %s", engineLines(t, build))
	begun := time.Now()
	// Name how long the rollback took, which the image check's run waits on
	defer func() { t.Logf("rollback: %s", time.Since(begun).Round(time.Second)) }()
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	name := fixture.VMName
	d := aVM(t, aDriver(t), name)
	m := vm.Machine{Name: name, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk, Data: fixture.VMData}
	t.Setenv(buildImage, release)
	// Stop when the VM fails to be created
	if err := d.Create(t.Context(), m); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	old := recorded(t, name).Image.Sum
	started(t, d)
	loaded, loadedErr := guest(t, d, name, "sh", "-c", imagesTagged)
	_, writeErr := guest(t, d, name, "sh", "-c", "printf %s '"+fixture.Message+"' > "+homeFolder+"/kept && sync")
	_, keyErr := guest(t, d, name, inTheCage("printf %s \""+fixture.Message+"\" > "+keptKey+" && chmod 600 "+keptKey)...)
	upErr := d.Stop(t.Context(), name)
	t.Setenv(buildImage, build)
	newer, newerErr := d.Stage(t.Context(), name)
	started(t, d)
	wrote, wroteErr := guest(t, d, name, inTheCage("cat "+keptKey+" && sync")...)
	downErr := d.Stop(t.Context(), name)
	t.Setenv(buildImage, release)
	back, backErr := d.Stage(t.Context(), name)
	started(t, d)

	disk, diskErr := guest(t, d, name, "readlink", "-f", dataDevice)
	mounts, mountErr := guest(t, d, name, "sh", "-c", "for p in "+dataMount+" /var/lib/containerd /var/lib/docker /var/lib/sysbox "+homeFolder+`; do findmnt -rn -o SOURCE,FSTYPE --target "$p"; done`)
	services, servicesErr := guest(t, d, name, "systemctl", "is-active", "docker", "sysbox-mgr", "sysbox-fs")
	runtimes, runtimesErr := guest(t, d, name, "docker", "info", "--format", "{{json .Runtimes}}")
	reloaded, reloadedErr := guest(t, d, name, "sh", "-c", imagesTagged)
	kept, keptErr := guest(t, d, name, "cat", homeFolder+"/kept")
	key, keyReadErr := guest(t, d, name, inTheCage("stat -c \"%U %a\" "+keptKey+" && cat "+keptKey)...)
	_, sharesErr := guest(t, d, name, "test", "-O", paths.GuestJobShares)
	rolled := recorded(t, name)

	// Require the trip to the newer image and back, the newer engine having run the cage on the data disk
	if upErr != nil || newerErr != nil || !newer || wroteErr != nil || wrote != fixture.Message || downErr != nil || backErr != nil || !back {
		t.Errorf("Stop() = %v, Stage() = %v, %v, key %q, %v, Stop() = %v, Stage() = %v, %v, want the build's image staged and its cage reading the key, then the release's staged again", upErr, newer, newerErr, wrote, wroteErr, downErr, back, backErr)
	}
	dev := strings.TrimSpace(disk)
	want := []string{dev + " ext4", dev + "[/containerd] ext4", dev + "[/docker] ext4", dev + "[/sysbox] ext4", dev + "[/home] ext4"}
	// Require each store and the home's folder still on the data disk
	if diff := cmp.Diff(want, strings.Split(strings.TrimSpace(mounts), "\n")); diskErr != nil || mountErr != nil || diff != "" {
		t.Errorf("mounts = %v, %v (-want +got):\n%s", diskErr, mountErr, diff)
	}
	// Require the older engine and the runtime up on the data the newer engine wrote
	if servicesErr != nil || strings.Join(strings.Fields(services), " ") != "active active active" || runtimesErr != nil || !strings.Contains(runtimes, `"sysbox-runc"`) {
		t.Errorf("services %q, %v, runtimes %q, %v, want every service active and sysbox-runc among the runtimes", services, servicesErr, runtimes, runtimesErr)
	}
	// Require the stack's images kept as the first boot loaded them
	if loadedErr != nil || reloadedErr != nil || loaded != reloaded {
		t.Errorf("the stack's images loaded at %q, %v, and after the rollback at %q, %v, want them kept as loaded", loaded, loadedErr, reloaded, reloadedErr)
	}
	// Require the home's file and the volume's root-only key kept
	if writeErr != nil || keptErr != nil || kept != fixture.Message || keyErr != nil || keyReadErr != nil || key != "root 600\n"+fixture.Message {
		t.Errorf("kept %q, %v, %v, key %q, %v, %v, want %q and a root-only key holding it", kept, writeErr, keptErr, key, keyErr, keyReadErr, fixture.Message)
	}
	// Require the jobs' shares on the data disk for the VM's user
	if sharesErr != nil {
		t.Errorf("the jobs' shares at %s = %v, want them the VM user's", paths.GuestJobShares, sharesErr)
	}
	// Require the machine to record the release's image alone
	if old == "" || rolled.Image.Sum != old || rolled.Staged.Sum != "" || rolled.Fallback.Sum != "" || rolled.Rejected.Sum != "" {
		t.Errorf("machine image %q, staged %q, fallback %q, rejected %q, want %q alone", rolled.Image.Sum, rolled.Staged.Sum, rolled.Fallback.Sum, rolled.Rejected.Sum, old)
	}
}
