//go:build e2e

package process_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// The cage reaches a host the allowlist holds through the host process, and an unlisted host stays refused.
func TestTheCageReachesTheListedHostsAlone(t *testing.T) {
	_, err := stacktest.O3s(t, "firewall", "add", "github.com", "--port", strconv.Itoa(fixture.Port))
	// Stop when the host stays closed
	if err != nil {
		t.Fatalf("o3s firewall add = %v", err)
	}
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("DevcontainerUp() = %v, want the stack raised", err)
	}

	_, listed := stacktest.ContainerExec(t, raised.ContainerID, "curl", "-fsS", "-o", "/dev/null", "https://github.com")
	_, unlisted := stacktest.ContainerExec(t, raised.ContainerID, "curl", "-fsS", "--max-time", "10", "-o", "/dev/null", "https://"+fixture.OtherHost)

	// Require the listed host reached and the unlisted one refused
	if listed != nil || unlisted == nil {
		t.Errorf("curl github.com = %v, curl %s = %v, want the first through and the second refused", listed, fixture.OtherHost, unlisted)
	}
}

// The cage holds every proxy variable as the stack's proxy file writes it, quotes and separators kept.
func TestTheCageHoldsTheProxyVariablesAsWritten(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(stacktest.Repo(t), "internal", "home", "stack", "proxy.env"))
	// Stop when the stack's proxy file fails to read
	if err != nil {
		t.Fatalf("Setup: read proxy.env = %v", err)
	}
	want := map[string]string{}
	// Take every assignment, past comments and blank lines
	for line := range strings.Lines(string(data)) {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		// Take a line that assigns a variable
		if ok && !strings.HasPrefix(name, "#") {
			want[name] = value
		}
	}
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	got := map[string]string{}
	// Read each variable inside the cage
	for name := range want {
		out, _ := stacktest.ContainerExec(t, raised.ContainerID, "printenv", name)
		got[name] = strings.TrimSuffix(out, "\n")
	}

	// Require every variable as written
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("proxy variables in the cage (-proxy.env +cage):\n%s", diff)
	}
}

// The ssh command git runs in the cage reaches a listed host through the bridge, far enough for the host to ask for a
// key.
func TestTheSSHCommandOfGitReachesAListedHostThroughTheBridge(t *testing.T) {
	_, err := stacktest.O3s(t, "firewall", "add", "github.com", "--port", strconv.Itoa(fixture.OtherPort))
	// Stop when the host stays closed
	if err != nil {
		t.Fatalf("Setup: o3s firewall add = %v", err)
	}
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	out, _ := stacktest.ContainerExecAs(t, raised.ContainerID, "ubuntu", "sh", "-c",
		`eval "$GIT_SSH_COMMAND" -o BatchMode=yes -o StrictHostKeyChecking=accept-new -T git@github.com 2>&1`)

	// Require the host's own answer to a session that holds no key
	if !strings.Contains(out, "Permission denied (publickey)") {
		t.Errorf("ssh git@github.com through the proxy command = %q, want the host to ask for a key", out)
	}
}

// A host allowed for a set time is reachable until its end and refused after it, with the stack running throughout.
func TestATimedHostClosesAtItsEnd(t *testing.T) {
	opened := time.Now()
	_, err := stacktest.O3s(t, "firewall", "add", "github.com", "--port", strconv.Itoa(fixture.Port), "--for", "90s")
	// Stop when the host stays closed
	if err != nil {
		t.Fatalf("o3s firewall add --for 90s = %v", err)
	}
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("DevcontainerUp() = %v, want the stack raised", err)
	}

	_, before := stacktest.ContainerExec(t, raised.ContainerID, "curl", "-fsS", "--max-time", "10", "-o", "/dev/null", "https://github.com")
	time.Sleep(time.Until(opened.Add(95 * time.Second)))
	_, after := stacktest.ContainerExec(t, raised.ContainerID, "curl", "-fsS", "--max-time", "10", "-o", "/dev/null", "https://github.com")

	// Report a host the cage failed to reach while it was open
	if before != nil {
		t.Errorf("curl https://github.com before the end = %v, want it reached", before)
	}
	// Report a host the cage still reached after its end
	if after == nil {
		t.Errorf("curl https://github.com after the end succeeded, want it refused")
	}
}
