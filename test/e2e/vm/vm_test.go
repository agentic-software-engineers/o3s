//go:build e2e

// Package vm_test covers the VM an o3s home lives in, booted on a real host through the o3s CLI alone.
package vm_test

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// probeSecret is the name of the secret the suite binds to the registry the probe reaches.
const probeSecret = "PROBE_TOKEN"

// proxyIssuer is the name of the CA behind every certificate the proxy shows for a host with a secret.
const proxyIssuer = "Egress Proxy CA"

// o3s init makes the home inside its VM, which boots the pinned Ubuntu, keeps to its own filesystems, runs the cage under
// Sysbox, leads the way out of the containers inside the cage through the host's proxy, opens in VS Code over an SSH entry
// that reaches the VM after a restart too, stops, and goes away with o3s cage rm --yes.
//
// The subtests share one VM in order, since every boot takes minutes.
func TestTheHomesVM(t *testing.T) {
	dir := stacktest.AVMHost(t)
	out, err := stacktest.O3sIn(t, dir, "init")
	// Stop when the home fails to come up in its VM
	if err != nil {
		t.Fatalf("o3s init = %v, want the home made inside its VM\n%s", err, out)
	}
	t.Cleanup(func() { _, _ = stacktest.O3sIn(t, dir, "cage", "rm", "--yes") })
	stacktest.ACageIn(t, dir)
	editor := anEditor(t)

	t.Run("leaves the folder it ran in as it was", func(t *testing.T) {
		entries, err := os.ReadDir(dir)
		// Require the folder empty, since the home lives in its VM alone
		if err != nil || len(entries) != 0 {
			t.Errorf("host folder = %v, %v, want it empty", entries, err)
		}
	})

	t.Run("holds the home inside the VM", func(t *testing.T) {
		out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "cat", "o3s/o3s.json")
		// Require the home's settings in the VM
		if err != nil || !strings.Contains(out, `"hosts"`) {
			t.Errorf("o3s cage shell --vm -- cat o3s/o3s.json = %v\n%s\nwant the home's settings", err, out)
		}
	})

	t.Run("boots the pinned Ubuntu", func(t *testing.T) {
		out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "cat", "/etc/os-release")
		// Require the release the template pins
		if err != nil || !strings.Contains(out, `VERSION_ID="26.04"`) {
			t.Errorf("o3s cage shell --vm -- cat /etc/os-release = %v\n%s\nwant Ubuntu 26.04", err, out)
		}
	})

	t.Run("keeps to its own filesystems", func(t *testing.T) {
		out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "mount")
		// Stop when the mounts stay unread
		if err != nil {
			t.Fatalf("o3s cage shell --vm -- mount = %v\n%s", err, out)
		}
		// Require the VM's own filesystems alone, free of any that carries host folders in
		for _, kind := range []string{"type 9p", "type virtiofs", "type fuse.sshfs", "type drvfs"} {
			// Name the host folder the VM sees
			if strings.Contains(out, kind) {
				t.Errorf("mount lists %q, want no host folder\n%s", kind, out)
			}
		}
	})

	t.Run("runs AppArmor", func(t *testing.T) {
		out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "cat", "/sys/module/apparmor/parameters/enabled")
		// Require the kernel to enforce AppArmor, which the cage's profile needs
		if err != nil || strings.TrimSpace(out) != "Y" {
			t.Errorf("o3s cage shell --vm -- cat /sys/module/apparmor/parameters/enabled = %v, %q, want Y", err, out)
		}
	})

	t.Run("offers the Sysbox runtime", func(t *testing.T) {
		out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "docker", "info", "--format", "{{json .Runtimes}}")
		// Require the runtime that runs the cage in a user namespace of its own
		if err != nil || !strings.Contains(out, `"sysbox-runc"`) {
			t.Errorf("o3s cage shell --vm -- docker info --format {{json .Runtimes}} = %v, %q, want sysbox-runc among them", err, out)
		}
	})

	t.Run("gives its user an id a container user namespace maps", func(t *testing.T) {
		out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "id", "-u")
		// Require the one id every host gets, inside the range a container user namespace maps
		if err != nil || strings.TrimSpace(out) != "1000" {
			t.Errorf("o3s cage shell --vm -- id -u = %v, %q, want 1000", err, out)
		}
	})

	t.Run("runs the cage under Sysbox in a user namespace of its own", func(t *testing.T) {
		out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "sh", "-c", `cd "$HOME/o3s" && "$HOME/.local/share/o3s/devcontainers/bin/devcontainer" up --workspace-folder .`)
		// Stop when the stack fails to come up in the VM, with the engine's view of it kept
		if err != nil {
			keepEngineView(t, dir)
			t.Fatalf("devcontainer up in the VM = %v\n%s", err, out)
		}
		id := regexp.MustCompile(`"containerId":"([0-9a-f]+)"`).FindStringSubmatch(out)
		// Stop when the CLI's output lacks a cage
		if id == nil {
			t.Fatalf("devcontainer up in the VM names no container\n%s", out)
		}
		out, err = stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "docker", "inspect", "--format", "{{.HostConfig.Runtime}}", id[1])
		// Require the runtime the VM offers for the cage
		if err != nil || strings.TrimSpace(out) != "sysbox-runc" {
			t.Errorf("cage runtime = %v, %q, want sysbox-runc", err, out)
		}
		out, err = stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "docker", "exec", id[1], "awk", "$1 == 0 { print $2 }", "/proc/self/uid_map")
		// Require root in the cage to map to an unprivileged id in the VM
		if err != nil || strings.TrimSpace(out) == "" || strings.TrimSpace(out) == "0" {
			t.Errorf("the cage's root maps to VM id %q, %v, want an unprivileged one", out, err)
		}
		out, err = stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "docker", "exec", id[1], "awk", "/^NoNewPrivs:/ { print $2 }", "/proc/1/status")
		// Require the cage's processes to keep the privileges they start with
		if err != nil || strings.TrimSpace(out) != "1" {
			t.Errorf("the cage's NoNewPrivs = %v, %q, want 1", err, out)
		}
		out, err = stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "docker", "exec", id[1], "sh", "-c", `ip -o link show | awk -F': ' '{ print $2 }'`)
		// Require the loopback as the cage's one network device, its way out held by the host process, read from the kernel
		// over netlink, since Sysbox's /sys/class/net shows the VM's devices
		if err != nil || strings.TrimSpace(out) != "lo" {
			t.Errorf("the cage's network devices = %v, %q, want lo alone", err, out)
		}
		out, err = stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "docker", "ps", "--format", `{{.Label "com.docker.compose.service"}}`)
		// Require the cage as the stack's one running service
		if err != nil || strings.TrimSpace(out) != "cage" {
			t.Errorf("docker ps in the VM = %v\n%s\nwant the cage running alone", err, out)
		}
	})

	t.Run("carries the way out to the containers the cage's Docker runs", func(t *testing.T) {
		stacktest.ANestedEngineIn(t, dir)
		out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "sh", "-c", `cd "$HOME/o3s" && `+
			// Let the registry the probe asks through, the one every home takes its cage and features from
			`o3s firewall add ghcr.io --port 443 && `+
			`"$HOME/.local/share/o3s/devcontainers/bin/devcontainer" up --workspace-folder . --remove-existing-container`)
		// Stop when the stack fails to come up again with its nested engine, with the engine's view of it kept
		if err != nil {
			keepEngineView(t, dir)
			t.Fatalf("devcontainer up in the VM with a nested engine = %v\n%s", err, out)
		}
		id := regexp.MustCompile(`"containerId":"([0-9a-f]+)"`).FindStringSubmatch(out)
		// Stop when the CLI's output lacks a cage
		if id == nil {
			t.Fatalf("devcontainer up in the VM names no container\n%s", out)
		}
		stacktest.ACageImageInside(t, dir, id[1])
		inCage := func(script string) (string, error) {
			return stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "docker", "exec", id[1], "sh", "-c", script)
		}
		dockerfile, err := os.ReadFile("testdata/probe/Dockerfile")
		// Stop when the probe's Dockerfile fails to read
		if err != nil {
			t.Fatalf("Setup: read the probe's Dockerfile = %v", err)
		}
		out, err = inCage(`echo ` + base64.StdEncoding.EncodeToString(dockerfile) + ` | base64 -d | docker build -q -t o3s-probe -`)
		// Require a nested build, its steps free of proxy settings, to reach a listed host through the proxy
		if err != nil {
			t.Fatalf("docker build of the probe in the cage = %v\n%s", err, out)
		}

		out, err = inCage(`docker run --rm o3s-probe curl -sS -o /dev/null -w '%{http_code}' https://ghcr.io/v2/`)
		// Require a nested container, free of proxy settings, to reach a listed host through the proxy
		if err != nil || strings.TrimSpace(out) != "401" {
			t.Errorf("a nested container's request to the registry = %v, %q, want the registry's 401", err, out)
		}
		out, err = inCage(`docker run --rm o3s-probe curl -sS --max-time 20 https://example.com`)
		// Require the proxy to turn away a host outside the allowlist
		if err == nil {
			t.Errorf("a nested container reached example.com\n%s\nwant it turned away", out)
		}
		out, err = inCage(`docker run --rm o3s-probe getent hosts ghcr.io`)
		// Require a nested container on the default bridge to resolve through the host
		if err != nil {
			t.Errorf("getent hosts ghcr.io in a nested container = %v\n%s\nwant an answer", err, out)
		}
		out, err = inCage(`docker run --rm -e HTTPS_PROXY=http://proxy.o3s.internal:3128 o3s-probe curl -sS -o /dev/null -w '%{http_code}' https://ghcr.io/v2/`)
		// Require the proxy's name, which a tool hands on with its settings, to lead a nested container to the proxy
		if err != nil || strings.TrimSpace(out) != "401" {
			t.Errorf("a nested container's request through proxy.o3s.internal = %v, %q, want the registry's 401", err, out)
		}
		out, err = inCage(`docker run --rm -e HTTPS_PROXY=http://proxy.o3s.internal:3128 o3s-probe curl -sS --max-time 20 https://example.com`)
		// Require the proxy behind the name to turn away a host outside the allowlist
		if err == nil || !strings.Contains(err.Error(), "403") {
			t.Errorf("a nested container's request to example.com through proxy.o3s.internal = %v\n%s\nwant the proxy's 403", err, out)
		}
		compose, err := os.ReadFile("testdata/compose/compose.yaml")
		// Stop when the stack's file fails to read
		if err != nil {
			t.Fatalf("Setup: read the stack's compose file = %v", err)
		}
		out, err = inCage(`echo ` + base64.StdEncoding.EncodeToString(compose) + ` | base64 -d > /tmp/o3s-probe.yaml && ` +
			`docker compose -f /tmp/o3s-probe.yaml run --rm probe; status=$?; docker compose -f /tmp/o3s-probe.yaml down >/dev/null 2>&1; exit $status`)
		// Require a Compose service on a network of its own to resolve and reach a listed host
		if err != nil || !strings.Contains(out, "401") {
			t.Errorf("a Compose service on its own network = %v, %q, want the registry's 401", err, out)
		}
		out, err = stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "sh", "-c", `cd "$HOME/o3s" && `+
			`echo `+fixture.TokenValue+` | o3s secret add `+probeSecret+` && o3s firewall add ghcr.io --port 443 --secret `+probeSecret)
		// Stop when the registry keeps its tunnel sealed
		if err != nil {
			t.Fatalf("Setup: bind a secret to ghcr.io in the VM = %v\n%s", err, out)
		}
		out, err = inCage(`docker run --rm o3s-probe sh -c "curl -sS -v -o /dev/null https://ghcr.io/v2/ 2>&1 | grep -i 'issuer:'"`)
		// Require a nested container to trust the proxy that opens the traffic of a host with a secret
		if err != nil || !strings.Contains(out, proxyIssuer) {
			t.Errorf("a nested container's TLS to a host with a secret = %v\n%s\nwant it through the proxy, issued by %s", err, out, proxyIssuer)
		}
		own := `curl -sS -v -o /dev/null --cacert /etc/ssl/certs/ca-certificates.crt https://ghcr.io/v2/ 2>&1 | grep -i 'issuer:'`
		// Let a client that keeps its own trust store meet the proxy once
		_, _ = inCage(`docker run --rm o3s-probe sh -c "` + own + `"`)
		out, err = inCage(`docker run --rm o3s-probe sh -c "` + own + `"`)
		// Require a client that keeps its own trust store to reach the host itself on its second try
		if err != nil || strings.Contains(out, proxyIssuer) || !strings.Contains(strings.ToLower(out), "issuer:") {
			t.Errorf("a nested client with its own trust store, on its second try = %v\n%s\nwant the host's own certificate", err, out)
			script, _ := os.ReadFile("testdata/probe/trust.sh")
			trust, err := inCage(`docker run --rm o3s-probe sh -c "echo ` + base64.StdEncoding.EncodeToString(script) +
				` | base64 -d > /tmp/trust.sh && sh /tmp/trust.sh '` + proxyIssuer + `' https://ghcr.io/v2/"`)
			t.Logf("what the nested client trusts (%v):\n%s", err, trust)
		}
	})

	t.Run("opens in VS Code over an SSH entry that reaches the VM", func(t *testing.T) {
		editor.use(t)
		out, err := stacktest.O3sIn(t, dir, "cage", "ide")
		// Stop when the editor stays closed
		if err != nil {
			t.Fatalf("o3s cage ide = %v\n%s", err, out)
		}
		opened, _ := os.ReadFile(filepath.Join(editor.bin, "code.log"))
		// Require the link to the cage over the VM's SSH entry
		if !strings.Contains(string(opened), "@ssh-remote+o3s/") {
			t.Errorf("the editor opened %q, want the cage over the SSH host o3s", opened)
		}
		// Require the system's SSH client to reach the VM through the entry
		if out, err := editor.ssh(t); err != nil {
			t.Errorf("ssh o3s = %v\n%s\nwant the VM reached through the entry o3s wrote", err, out)
		}
	})

	exportLogsOnFailure(t, dir)

	t.Run("stops and starts again", func(t *testing.T) {
		// Stop when the VM fails to stop
		if out, err := stacktest.O3sIn(t, dir, "cage", "stop"); err != nil {
			t.Fatalf("o3s cage stop = %v\n%s", err, out)
		}
		// Stop when the stopped VM fails to start again
		if out, err := stacktest.O3sIn(t, dir, "cage", "start"); err != nil {
			t.Fatalf("o3s cage start after stop = %v\n%s", err, out)
		}
		// Require the restarted VM to run commands
		if out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "true"); err != nil {
			t.Errorf("o3s cage shell --vm -- true after a restart = %v\n%s", err, out)
		}
	})

	t.Run("stays reachable over SSH after a restart", func(t *testing.T) {
		editor.use(t)
		// Require the entry to find the VM wherever its new start placed it
		if out, err := editor.ssh(t); err != nil {
			t.Errorf("ssh o3s after a restart = %v\n%s\nwant the VM reached at the address it holds now", err, out)
		}
	})

	t.Run("goes away with o3s cage rm --yes", func(t *testing.T) {
		out, err := stacktest.O3sIn(t, dir, "cage", "rm", "--yes")
		// Stop when the VM stays
		if err != nil {
			t.Fatalf("o3s cage rm --yes = %v\n%s", err, out)
		}
		// Require the VM to be gone
		if out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "true"); err == nil {
			t.Errorf("o3s cage shell --vm -- true after rm = nil error, want a failure\n%s", out)
		}
	})
}

// editor is a user's machine with a stand-in for the VS Code CLI, which keeps the link it opens, and a home folder of its
// own that holds the user's SSH config.
type editor struct {
	home, bin string
}

// anEditor lays out the stand-in and the home folder, which outlive every subtest that uses them.
func anEditor(t *testing.T) editor {
	t.Helper()
	e := editor{home: t.TempDir()}
	e.bin = filepath.Join(e.home, "bin")
	name, script := "code", "#!/bin/sh\necho \"$@\" > \"$(dirname \"$0\")/code.log\"\n"
	// Write a batch file where the system runs one in place of a shell script
	if runtime.GOOS == "windows" {
		name, script = "code.cmd", "@echo %* > \"%~dp0code.log\"\r\n"
	}
	// Stop when the stand-in fails to appear
	if err := os.MkdirAll(e.bin, 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the stand-in stays unwritten
	if err := os.WriteFile(filepath.Join(e.bin, name), []byte(script), 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return e
}

// use puts the stand-in first on PATH and the home folder in place of the user's for the subtest.
func (e editor) use(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", e.bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", e.home)
	t.Setenv("USERPROFILE", e.home)
}

// ssh runs a command in the home's VM with the system's SSH client, through the SSH config o3s wrote for the user.
func (e editor) ssh(t *testing.T) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "ssh", "-F", filepath.Join(e.home, ".ssh", "config"), "-o", "BatchMode=yes", "o3s", "true")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// failureLogsSetting names the folder a failing run keeps the home's logs in, for the workflow to upload.
const failureLogsSetting = "O3S_FAILURE_LOGS"

// exportLogsOnFailure keeps the logs of the home's host process in the VM and of the VM manager on this host in the
// folder the run names, once a subtest has failed and while the VM still holds the logs of that boot.
func exportLogsOnFailure(t *testing.T, dir string) {
	t.Helper()
	logs := os.Getenv(failureLogsSetting)
	// Leave a passing run's logs, or a run that names no folder, to the VM
	if !t.Failed() || logs == "" {
		return
	}
	// Stop when the folder for the logs fails to appear
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Logf("keep the logs in %s = %v", logs, err)
		return
	}
	host, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "sh", "-c", `cat "${XDG_STATE_HOME:-$HOME/.local/state}/o3s/homes/o3s/host.log"`)
	// Note a host log the VM fails to hand over
	if err != nil {
		t.Logf("read the host process's log in the VM = %v", err)
	}
	_ = os.WriteFile(filepath.Join(logs, "host.log"), []byte(host), 0o600)
	vm, _ := os.ReadFile(filepath.Join(os.Getenv("XDG_STATE_HOME"), "o3s", "homes", "o3s", "vm.log"))
	_ = os.WriteFile(filepath.Join(logs, "vm.log"), vm, 0o600)
}

// engineView is the script that reads the VM engine's view of the home's stack: its containers, the cage's state, health
// and log, the engine's recent events, and the stack's own words when it comes up once more. Every step runs under a time
// limit and goes on whatever the one before it met.
const engineView = `cd "$HOME/o3s/.devcontainer" || exit 1
step() { echo "### $*"; timeout 60 "$@" 2>&1; echo "### exit $?"; }
step docker compose -f compose.yaml ps -a
step docker ps -a --no-trunc
for id in $(docker ps -aq --filter label=com.docker.compose.service=cage); do
  step docker inspect --format '{{json .State}}' "$id"
  step docker logs --tail 300 "$id"
done
step docker events --since 30m --until "$(date +%s)"
extra="$(ls -t /tmp/devcontainercli-*/docker-compose/*.yml 2>/dev/null | head -n 1)"
step docker compose -f compose.yaml ${extra:+-f "$extra"} up -d`

// engineViewFile is the file in the run's logs folder that gathers the engine's view of every stack that failed to come up.
const engineViewFile = "engine.txt"

// keepEngineView keeps the VM engine's view of the home's stack once the stack fails to come up, in the folder the run
// names for its logs, and in the test's own log where the run names none.
func keepEngineView(t *testing.T, dir string) {
	t.Helper()
	view, _ := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "sh", "-c", engineView)
	logs := os.Getenv(failureLogsSetting)
	// Show the view right in the test's log where the run keeps no logs folder
	if logs == "" {
		t.Logf("the engine's view of the stack:\n%s", view)
		return
	}
	// Note a logs folder that fails to appear, with the view in the test's log
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Logf("keep the engine's view in %s = %v\n%s", logs, err, view)
		return
	}
	path := filepath.Join(logs, engineViewFile)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	// Note a file that fails to open, with the view in the test's log
	if err != nil {
		t.Logf("keep the engine's view in %s = %v\n%s", path, err, view)
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "## %s\n%s\n", t.Name(), view)
	t.Logf("the engine's view of the stack is in %s", path)
}
