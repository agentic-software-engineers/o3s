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
	return labelledVolumes(t, restart.ToolLabel, project)
}

// labelledVolumes lists the volumes of a stack that carry a label.
func labelledVolumes(t *testing.T, label, project string) []string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", "volume", "ls", "-q", "--filter", "label="+label, "--filter", "label=com.docker.compose.project="+project).Output()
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

// A start hands the cage each tool as its image ships it, over whatever the volume held, so a rebuild runs the tools of
// the images the stack names.
func TestAStartHandsTheCageEachToolAsItsImageShipsIt(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	project := projectOf(t, raised.ContainerID)
	bridge := path.Base(release.BridgeImage)
	// Put another file in the bridge's place in its volume
	if out, err := exec.CommandContext(t.Context(), "docker", "run", "--rm", "-v", project+"_bridge:/tools", "--entrypoint", "/bin/sh", release.CageImage+":latest", "-c", "rm -f /tools/"+bridge+" && echo other > /tools/"+bridge).CombinedOutput(); err != nil {
		t.Fatalf("Setup: replace the bridge in its volume = %v\n%s", err, out)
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
	// Require the bridge its image ships, which answers its usage
	if _, err := stacktest.ContainerExec(t, again.ContainerID, path.Join(toolFolders["bridge"], bridge), "copy"); err == nil || !strings.Contains(err.Error(), "usage: o3s-bridge") {
		t.Errorf("the bridge after a start = %v, want the bridge its image ships, answering with its usage", err)
	}
}

// o3s cage rm takes the tool volumes and the cage's SSH host key along with the stack's containers, and keeps the
// projects.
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
	// Stop when the stack lacks the volume of its host key
	if got := labelledVolumes(t, restart.HostKeyLabel, project); len(got) != 1 {
		t.Fatalf("Setup: host key volumes = %v, want one", got)
	}

	_, rmErr := stacktest.O3s(t, "cage", "rm", "--yes")

	// Require the tool volumes gone
	if got := toolVolumes(t, project); rmErr != nil || len(got) != 0 {
		t.Errorf("o3s cage rm = %v, tool volumes after = %v, want none", rmErr, got)
	}
	// Require the host key gone
	if got := labelledVolumes(t, restart.HostKeyLabel, project); len(got) != 0 {
		t.Errorf("host key volumes after o3s cage rm = %v, want none", got)
	}
	// Require the projects kept
	if err := exec.CommandContext(t.Context(), "docker", "volume", "inspect", project+"_projects").Run(); err != nil {
		t.Errorf("the projects volume after o3s cage rm = %v, want it kept", err)
	}
}
