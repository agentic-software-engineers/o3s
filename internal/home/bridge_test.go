package home_test

import (
	"os"
	"path"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/restart"
)

// stackFile hands back a file of the stack the binary holds.
func stackFile(t *testing.T, file string) string {
	t.Helper()
	data, err := home.Files.ReadFile("stack/" + file)
	// Stop when the stack lacks the file
	if err != nil {
		t.Fatalf("Setup: read %s = %v", file, err)
	}
	return string(data)
}

// shippedBridge hands back where the bridge image places its binary, the target of the image's last copy.
func shippedBridge(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../images/bridge/Dockerfile")
	// Stop when the image's definition stays unread
	if err != nil {
		t.Fatalf("Setup: read the bridge image's Dockerfile = %v", err)
	}
	shipped := ""
	// Take the target of every copy into the final image, the last one standing
	for line := range strings.Lines(string(data)) {
		// Take a copy out of the build stage
		if strings.HasPrefix(line, "COPY --from=build ") {
			fields := strings.Fields(line)
			shipped = fields[len(fields)-1]
		}
	}
	return shipped
}

// mountOf hands back where the cage mounts a volume, the target that follows the volume's name in its read-only entry.
func mountOf(compose, volume string) string {
	_, rest, _ := strings.Cut(compose, "      - "+volume+":")
	target, _, _ := strings.Cut(rest, ":ro\n")
	return target
}

// copyOf hands back the program a tool's service runs and the folder it copies that program into.
func copyOf(compose, service string) (string, string) {
	_, rest, _ := strings.Cut(compose, "\n  "+service+":\n")
	_, line, _ := strings.Cut(rest, "command: ")
	line, _, _ = strings.Cut(line, "\n")
	var command []string
	// Read the command as the list it is written as
	for field := range strings.SplitSeq(strings.Trim(line, "[]"), ",") {
		command = append(command, strings.Trim(strings.TrimSpace(field), `"`))
	}
	// Hand back nothing for a command other than a copy
	if len(command) != 3 || command[1] != "copy" {
		return "", ""
	}
	return command[0], command[2]
}

// Each tool's service copies the program its image ships into the folder of the volume the cage mounts, read-only.
func TestEachToolsServiceHandsItsProgramToTheCage(t *testing.T) {
	compose := stackFile(t, "compose.yaml")

	// Check the service of every tool
	for _, service := range []string{"bridge", "nri"} {
		program, folder := copyOf(compose, service)

		// Require a copy of a program into the folder its volume fills, and the cage mounting that volume read-only
		if program == "" || !strings.Contains(compose, "      - "+service+":"+folder+"\n") || mountOf(compose, service) == "" {
			t.Errorf("%s copies %q into %q, cage mount %q, want its program copied into its volume and that volume mounted read-only", service, program, folder, mountOf(compose, service))
		}
	}
}

// The volumes of the tools carry the label that lets them go with the stack's containers.
func TestTheToolVolumesGoWithTheStack(t *testing.T) {
	compose := stackFile(t, "compose.yaml")
	_, volumes, _ := strings.Cut(compose, "\nvolumes:\n")

	// Check the volume of every tool
	for _, volume := range []string{"bridge", "nri"} {
		want := "  " + volume + ":\n    labels:\n      " + restart.ToolLabel + ": \"true\"\n"

		// Require the label on the volume
		if !strings.Contains(volumes, want) {
			t.Errorf("the volumes lack %q:\n%s", want, volumes)
		}
	}
}

// The cage keeps its SSH host key in a volume that carries the label that lets it go with the stack's containers.
func TestTheHostKeyVolumeGoesWithTheStack(t *testing.T) {
	compose := stackFile(t, "compose.yaml")
	_, volumes, _ := strings.Cut(compose, "\nvolumes:\n")
	want := "  sshd:\n    labels:\n      " + restart.HostKeyLabel + ": \"true\"\n"

	// Require the cage to mount the volume where its sshd takes the key from
	if !strings.Contains(compose, "      - sshd:/etc/ssh/o3s\n") {
		t.Errorf("the cage lacks the mount sshd:/etc/ssh/o3s:\n%s", compose)
	}
	// Require the label on the volume
	if !strings.Contains(volumes, want) {
		t.Errorf("the volumes lack %q:\n%s", want, volumes)
	}
}

// The cage runs the bridge under the name of the image it ships in, from where the stack mounts that image, both as
// its command and as the proxy command git over ssh runs.
func TestTheCageRunsTheBridgeByTheNameOfItsImage(t *testing.T) {
	compose := stackFile(t, "compose.yaml")
	bridge := path.Join(mountOf(compose, "bridge"), path.Base(release.BridgeImage))
	program, _ := copyOf(compose, "bridge")

	got := map[string]string{"image": shippedBridge(t), "service": program}
	// Take the program the cage's command runs at its end
	for line := range strings.Lines(stackFile(t, "cage/start.sh")) {
		// Take the line that hands the cage over to the bridge
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "exec" {
			got["start.sh"] = fields[1]
		}
	}
	_, command, _ := strings.Cut(assignments(t, "proxy.env")["GIT_SSH_COMMAND"], `ProxyCommand="`)
	got["proxy.env"], _, _ = strings.Cut(command, " ")

	want := map[string]string{"image": "/" + path.Base(release.BridgeImage), "service": "/" + path.Base(release.BridgeImage), "start.sh": bridge, "proxy.env": bridge}
	// Require every use on the bridge by its image's name
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the bridge's paths (-want +got):\n%s", diff)
	}
}
