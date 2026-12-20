//go:build e2e

package process_test

import (
	"os/exec"
	"path"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/restart"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// toolFolders are where the cage finds each tool its stack's services hand it.
var toolFolders = map[string]string{"bridge": "/opt/o3s", "nri": "/usr/libexec/docker/nri-plugins"}

// projectOf reads the name Compose runs the cage's stack under.
func projectOf(t *testing.T, id string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", "inspect", "--format", `{{index .Config.Labels "com.docker.compose.project"}}`, id).Output()
	// Stop when the cage's stack stays unknown
	if err != nil {
		t.Fatalf("Setup: read the cage's stack = %v", err)
	}
	return strings.TrimSpace(string(out))
}

// toolVolumes lists the tool volumes of a stack.
func toolVolumes(t *testing.T, project string) []string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", "volume", "ls", "-q", "--filter", "label="+restart.ToolLabel, "--filter", "label=com.docker.compose.project="+project).Output()
	// Stop when the engine fails to list the volumes
	if err != nil {
		t.Fatalf("list the tool volumes = %v", err)
	}
	return strings.Fields(string(out))
}

// The cage runs the tools its stack's services hand it, and holds them read-only.
func TestTheCageHoldsItsToolsReadOnly(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	bridge := path.Join(toolFolders["bridge"], path.Base(release.BridgeImage))
	_, runErr := stacktest.ContainerExec(t, raised.ContainerID, "test", "-x", bridge)

	// Require the bridge in place to run
	if runErr != nil {
		t.Errorf("test -x %s = %v, want the bridge in place", bridge, runErr)
	}
	// Require every tool folder refused to a write, by root as well
	for service, folder := range toolFolders {
		// Report a folder the cage writes to
		if out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "touch", path.Join(folder, "written")); err == nil {
			t.Errorf("the cage wrote into the %s folder %s, want it read-only\n%s", service, folder, out)
		}
	}
}

// A start leaves each tool volume holding its tool alone, so a rebuild hands the cage the tools of the images it names.
func TestAStartLeavesEachToolVolumeToItsToolAlone(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	project := projectOf(t, raised.ContainerID)
	// Leave a stray tool in each volume, as an earlier image might
	for service := range toolFolders {
		volume := project + "_" + service
		// Stop when the stray tool stays out of the volume
		if out, err := exec.CommandContext(t.Context(), "docker", "run", "--rm", "-v", volume+":/tools", "--entrypoint", "/bin/sh", release.CageImage+":latest", "-c", "touch /tools/stray").CombinedOutput(); err != nil {
			t.Fatalf("Setup: leave a stray tool in %s = %v\n%s", volume, err, out)
		}
	}
	// Stop when the cage keeps running
	if _, err := stacktest.O3s(t, "cage", "stop"); err != nil {
		t.Fatalf("Setup: o3s cage stop = %v", err)
	}

	again, err := stacktest.DevcontainerUp(t)

	// Stop when the stack fails to come up again
	if err != nil {
		t.Fatalf("DevcontainerUp() again = %v", err)
	}
	// Require every tool folder free of the stray tool
	for service, folder := range toolFolders {
		// Report a folder that keeps the stray tool
		if _, err := stacktest.ContainerExec(t, again.ContainerID, "test", "-e", path.Join(folder, "stray")); err == nil {
			t.Errorf("the %s folder %s keeps a stray tool, want its tool alone", service, folder)
		}
	}
}

// o3s cage rm takes the tool volumes along with the stack's containers, and keeps the projects.
func TestCageRmTakesTheToolVolumesAlong(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	project := projectOf(t, raised.ContainerID)
	// Stop when the stack lacks its tool volumes
	if got := toolVolumes(t, project); len(got) != len(toolFolders) {
		t.Fatalf("Setup: tool volumes = %v, want one per tool", got)
	}

	_, rmErr := stacktest.O3s(t, "cage", "rm", "--yes")

	// Require the tool volumes gone
	if got := toolVolumes(t, project); rmErr != nil || len(got) != 0 {
		t.Errorf("o3s cage rm = %v, tool volumes after = %v, want none", rmErr, got)
	}
	// Require the projects kept
	if err := exec.CommandContext(t.Context(), "docker", "volume", "inspect", project+"_projects").Run(); err != nil {
		t.Errorf("the projects volume after o3s cage rm = %v, want it kept", err)
	}
}
