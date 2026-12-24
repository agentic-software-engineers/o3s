package host

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/agentic-software-engineers/o3s/internal/need"
)

// The oldest versions the cage's stack runs on, which mount o3s's own tools into the cage from their images.
const (
	// minEngine is the oldest Docker Engine that mounts an image into a container.
	minEngine = "28.0.0"
	// minCompose is the oldest Compose that starts the cage anew when an image it mounts changes.
	minCompose = "5.1.0"
)

// ErrOldEngine reports a Docker Engine or Compose older than the cage's stack runs on.
var ErrOldEngine = errors.New("the cage needs a newer Docker")

// CheckEngine requires the Docker Engine and the Compose this machine runs to mount the cage's tools from their images.
func CheckEngine(ctx context.Context) error {
	return need.Missing(engineNeeds(ctx))
}

// engineNeeds names the Docker Engine and the Compose the cage's stack needs, each with the version Docker reports or
// the step that brings it.
func engineNeeds(ctx context.Context) []need.Need {
	parts := []struct{ name, minimum, absent, older string }{
		{"Docker Engine", minEngine, "install or start Docker Engine", "update Docker Engine"},
		{"Compose", minCompose, "install the Docker Compose plugin", "update the Docker Compose plugin"},
	}
	commands := [][]string{{"version", "--format", "{{.Server.Version}}"}, {"compose", "version", "--short"}}
	needs := make([]need.Need, len(parts))
	// Hold each part to its oldest version
	for i, part := range parts {
		have, err := versionOf(ctx, part.name, commands[i])
		// Name the step that brings a part whose version stays out of reach
		switch {
		case err != nil:
			needs[i] = need.Need{Name: part.name, Software: true, Says: fmt.Sprintf("fix: %s %s or later", part.absent, part.minimum), Err: err}
		case semver.Compare("v"+have, "v"+part.minimum) < 0:
			needs[i] = need.Need{
				Name: part.name, Software: true, Says: fmt.Sprintf("fix: %s %s to %s or later", part.older, have, part.minimum),
				Err: fmt.Errorf("%w: it runs on %s %s or later, but Docker reports %s", ErrOldEngine, part.name, part.minimum, have),
			}
		default:
			needs[i] = need.Need{Name: part.name, Software: true, Met: true, Says: have}
		}
	}
	return needs
}

// versionPattern matches the version a Docker part names, a leading v and a build suffix allowed.
var versionPattern = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)`)

// versionOf asks Docker for the version of one part, named for its errors, and hands back its major, minor and patch.
func versionOf(ctx context.Context, name string, args []string) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	// Name a part out of reach
	if err != nil {
		return "", fmt.Errorf("ask Docker for the version of its %s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	m := versionPattern.FindStringSubmatch(strings.TrimSpace(string(out)))
	// Hand back a version in another shape
	if m == nil {
		return "", fmt.Errorf("read the version Docker names for its %s, %q", name, strings.TrimSpace(string(out)))
	}
	return m[1], nil
}
