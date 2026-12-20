package stacktest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Raised is what the devcontainer CLI reports about the stack it raised.
type Raised struct {
	Outcome     string `json:"outcome"`
	ContainerID string `json:"containerId"`
}

// DevcontainerUp raises the stack of the test's home, built from this branch, the way the editor does. It removes the
// stack once the test ends, since devcontainer up reuses a running stack whatever home raised it, and keeps the logs of
// a failing test before.
func DevcontainerUp(tb testing.TB) (Raised, error) {
	tb.Helper()
	dir := devHome(tb)
	tb.Cleanup(func() {
		keepLogsOnFailure(tb, dir)
		// Report a stack that outlives its test
		if _, err := compose(context.WithoutCancel(tb.Context()), tb, "rm", "--stop", "--force"); err != nil {
			tb.Errorf("Cleanup: %v", err)
		}
	})
	// Keep what Compose prints in the CLI's log, which holds it when the log comes as JSON records
	out, err := run(tb.Context(), tb, "devcontainer", "up", "--workspace-folder", dir, "--log-format", "json")
	// Hand back the refusal the CLI reports
	if err != nil {
		return Raised{}, err
	}
	var raised Raised
	// Hand back a report the CLI printed in another shape than its result
	if err := json.Unmarshal([]byte(out), &raised); err != nil {
		return Raised{}, fmt.Errorf("read the devcontainer result %q: %w", out, err)
	}
	return raised, healthy(tb, raised.ContainerID)
}

// healthyWait is how long a cage may take to report healthy, its bridge to the host's sockets ready.
const healthyWait = time.Minute

// healthy waits until the container reports healthy, as compose's own wait does.
func healthy(tb testing.TB, id string) error {
	tb.Helper()
	deadline := time.Now().Add(healthyWait)
	// Ask again until the container reports healthy or the time runs out
	for {
		state, err := run(tb.Context(), tb, "docker", "inspect", "--format", "{{.State.Health.Status}}", id)
		// Hand back the container once it reports healthy
		if err == nil && strings.TrimSpace(state) == "healthy" {
			return nil
		}
		// Report a container that stays unhealthy past the wait
		if time.Now().After(deadline) {
			return fmt.Errorf("container %s reports %q after %s, want healthy", id, strings.TrimSpace(state), healthyWait)
		}
		time.Sleep(time.Second)
	}
}

// ContainerExec runs a command in a running container and hands back what it printed.
func ContainerExec(tb testing.TB, id string, command ...string) (string, error) {
	tb.Helper()
	return run(tb.Context(), tb, "docker", append([]string{"exec", id}, command...)...)
}

// composeLine is a home's pointer to its stack, which the dev overlay joins.
const composeLine = `"dockerComposeFile": "compose.yaml"`

// overlaid holds, per test, whether its home's config names the dev overlay already.
var overlaid sync.Map

// devHome hands back the test's home with its config joining the dev overlay, so every image comes from this branch.
func devHome(tb testing.TB) string {
	tb.Helper()
	dir := aHome(tb)
	// Hand back a home whose config names the overlay already
	if _, ok := overlaid.Load(tb); ok {
		return dir
	}
	path := filepath.Join(dir, ".devcontainer", "devcontainer.json")
	config, err := os.ReadFile(path)
	// Stop when the home's config stays unread
	if err != nil {
		tb.Fatalf("Setup: read the home's config: %v", err)
	}
	// Stop when the home's config points at its stack another way
	if !strings.Contains(string(config), composeLine) {
		tb.Fatalf("Setup: the home's config lacks %s", composeLine)
	}
	dev := fmt.Sprintf(`"dockerComposeFile": ["compose.yaml", %q]`, filepath.Join(Repo(tb), "test", "stacktest", "compose.dev.yaml"))
	// Stop when the config stays unwritten
	if err := os.WriteFile(path, []byte(strings.Replace(string(config), composeLine, dev, 1)), 0o644); err != nil {
		tb.Fatalf("Setup: write the home's config: %v", err)
	}
	overlaid.Store(tb, true)
	tb.Cleanup(func() { overlaid.Delete(tb) })
	return dir
}

// ContainerExecAs runs a command in a running container as the user given and hands back what it printed.
func ContainerExecAs(tb testing.TB, id, user string, command ...string) (string, error) {
	tb.Helper()
	return run(tb.Context(), tb, "docker", append([]string{"exec", "-u", user, id}, command...)...)
}

// featuresLine is the empty feature list a fresh home's config holds.
const featuresLine = `"features": {}`

// nestedEngineRef is the feature that gives the cage an engine of its own, rootless or rootful as the runtime allows.
const nestedEngineRef = "ghcr.io/agentic-software-engineers/devcontainer-features/dind:7"

// nestedEngine is the feature list that holds the nested engine alone.
const nestedEngine = `"features": {"` + nestedEngineRef + `": {}}`

// ANestedEngine gives the test's home the dind feature, so its cage runs an engine of its own.
func ANestedEngine(tb testing.TB) {
	tb.Helper()
	nestedEngineAt(tb, aHome(tb))
}

// ANestedEngineIn gives the default home, whose files this machine keeps for its VM, the dind feature the way a user adds
// it, with the hosts it names, so its cage runs an engine of its own, and hands the home's files to the VM with o3s init
// run in the folder.
func ANestedEngineIn(tb testing.TB, dir string) {
	tb.Helper()
	// Stop at the first step that fails
	for _, args := range [][]string{{"feature", "add", nestedEngineRef, "--no-preview"}, {"init"}} {
		// Stop when the step fails
		if out, err := O3sIn(tb, dir, args...); err != nil {
			tb.Fatalf("Setup: o3s %s = %v\n%s", strings.Join(args, " "), err, out)
		}
	}
}

// nestedEngineAt gives the home in the folder the dind feature in place of its empty feature list.
func nestedEngineAt(tb testing.TB, home string) {
	tb.Helper()
	path := filepath.Join(home, ".devcontainer", "devcontainer.json")
	config, err := os.ReadFile(path)
	// Stop when the home's config stays unread
	if err != nil {
		tb.Fatalf("Setup: read the home's config: %v", err)
	}
	// Stop when the home's config lists features of its own
	if !strings.Contains(string(config), featuresLine) {
		tb.Fatalf("Setup: the home's config lacks %s", featuresLine)
	}
	// Stop when the config stays unwritten
	if err := os.WriteFile(path, []byte(strings.Replace(string(config), featuresLine, nestedEngine, 1)), 0o644); err != nil {
		tb.Fatalf("Setup: write the home's config: %v", err)
	}
}
