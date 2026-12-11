package home_test

import (
	"os"
	"path"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/release"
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

// mountOf hands back where the compose file mounts an image into the cage, the target that follows its source.
func mountOf(compose, image string) string {
	_, rest, _ := strings.Cut(compose, "source: "+image+":latest\n")
	_, target, _ := strings.Cut(rest, "target: ")
	mount, _, _ := strings.Cut(target, "\n")
	return mount
}

// The cage runs the bridge under the name of the image it ships in, from where the stack mounts that image, both as
// its command and as the proxy command git over ssh runs.
func TestTheCageRunsTheBridgeByTheNameOfItsImage(t *testing.T) {
	bridge := path.Join(mountOf(stackFile(t, "compose.yaml"), release.BridgeImage), path.Base(release.BridgeImage))

	got := map[string]string{"image": shippedBridge(t)}
	// Take the program the cage's command runs at its end
	for line := range strings.Lines(stackFile(t, "cage/start.sh")) {
		// Take the line that hands the cage over to the bridge
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "exec" {
			got["start.sh"] = fields[1]
		}
	}
	_, command, _ := strings.Cut(assignments(t, "proxy.env")["GIT_SSH_COMMAND"], `ProxyCommand="`)
	got["proxy.env"], _, _ = strings.Cut(command, " ")

	// Require every use on the bridge by its image's name
	want := map[string]string{"image": "/" + path.Base(release.BridgeImage), "start.sh": bridge, "proxy.env": bridge}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the bridge's paths (-want +got):\n%s", diff)
	}
}
