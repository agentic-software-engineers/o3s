//go:build e2e

// Package vm_test covers the VM an o3s home lives in, booted on a real host through the o3s CLI alone.
package vm_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/size"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// probeSecret is the name of the secret the suite binds to the registry the probe reaches.
const probeSecret = "PROBE_TOKEN"

// buildFeature is a feature whose install downloads its tool from github.com over TLS during the build, a host its
// tool binds secrets to once the cage runs.
const buildFeature = "ghcr.io/agentic-software-engineers/devcontainer-features/gh"

// vscodeCommit is the VS Code release whose server the editor copies in, 1.150.0.
const vscodeCommit = "c1c08d4bc39acf595a956a93846b9cd257d466af"

// vscodeHost is the host the editor's extensions download the server from.
const vscodeHost = "https://update.code.visualstudio.com/"

// vscodeServerURL is where the editor's extensions download the server, by commit and architecture.
const vscodeServerURL = vscodeHost + "commit:%s/server-linux-%s/stable"

// remoteUser is the user VS Code connects to the cage as, as the stack's devcontainer.json names it.
const remoteUser = "ubuntu"

// o3s init makes the home's VM on this system's own engine, which boots the pinned Ubuntu, keeps to its own
// filesystems, runs the cage under Sysbox within the process limit, keeps the cage's way out as every home does, opens
// in VS Code over an SSH entry that reaches the VM after a restart too, runs VS Code's server copied in from the user's
// machine in the VM and in the cage, stops, and goes away with o3s cage rm --yes.
//
// The subtests share one VM in order, since every boot takes minutes.
func TestTheHomesVM(t *testing.T) {
	dir := aHomesVM(t)
	editor := anEditor(t)
	server := aVSCodeServer(t)

	t.Run("leaves the folder it ran in as it was", func(t *testing.T) {
		entries, err := os.ReadDir(dir)
		// Require the folder empty, since o3s keeps the home's files in a folder of its own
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
		// Keep what Compose prints in the CLI's log, which holds it when the log comes as JSON records
		out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "sh", "-c", `cd "$HOME/o3s" && "$HOME/.local/share/o3s/devcontainers/bin/devcontainer" up --workspace-folder . --log-format json`)
		// Stop when the stack fails to come up in the VM
		if err != nil {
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
		out, err = stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "docker", "inspect", "--format", "{{.HostConfig.NanoCpus}} {{.HostConfig.Memory}} {{.HostConfig.MemorySwap}} {{.HostConfig.PidsLimit}}", id[1])
		// Require the VM's processors and memory shared with the cage, within the process limit
		if want := fmt.Sprintf("0 0 0 %d", size.Pids); err != nil || strings.TrimSpace(out) != want {
			t.Errorf("cage limits = %v, %q, want %q", err, out, want)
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

	t.Run("keeps the cage's way out as every home does", func(t *testing.T) {
		stacktest.TheNetworkCases(t, vmHome{dir: dir})
	})

	t.Run("builds a feature whose download host carries its run secrets", func(t *testing.T) {
		// Stop when the feature fails to join the home
		if out, err := stacktest.O3sIn(t, dir, "feature", "add", buildFeature); err != nil {
			t.Fatalf("Setup: o3s feature add %s = %v\n%s", buildFeature, err, out)
		}

		out, err := stacktest.O3sIn(t, dir, "cage", "rebuild")
		// Require the feature's TLS download through the proxy to trust the proxy's CA during the rebuild a user asks for
		if err != nil {
			t.Errorf("o3s cage rebuild with a feature that downloads through the proxy = %v\n%s\nwant the build to trust the proxy", err, out)
		}
		out, err = stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "sh", "-c", `cd "$HOME/o3s" && `+
			`"$HOME/.local/share/o3s/devcontainers/bin/devcontainer" read-configuration --workspace-folder . --include-merged-configuration`)
		// Require the merged config read through the base the build arg names, with the user the cage runs as
		if err != nil || !regexp.MustCompile(`"mergedConfiguration":\{.*"remoteUser":"ubuntu"`).MatchString(out) {
			t.Errorf("devcontainer read-configuration --include-merged-configuration = %v\n%s\nwant the merged config with remoteUser ubuntu", err, out)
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

	t.Run("runs VS Code's server copied in over SSH with no network of its own", func(t *testing.T) {
		editor.use(t)
		archive := server.archive(t, dir)
		out, err := editor.run(t, "", nil, "ssh", "o3s", "sudo -n unshare --net -- curl -sS --max-time 20 "+vscodeHost)
		// Stop when the network the server runs in reaches the download host, so Remote - SSH falls back to the copy
		if err == nil || !strings.Contains(out, "curl: (") {
			t.Fatalf("Setup: curl %s in the server's network = %v\n%s\nwant it out of reach", vscodeHost, err, out)
		}
		folder := ".vscode-server/bin/" + vscodeCommit
		// Stop when the server's folder fails to appear in the VM
		if out, err := editor.run(t, "", nil, "ssh", "o3s", "mkdir -p "+folder); err != nil {
			t.Fatalf("Setup: mkdir -p %s in the VM = %v\n%s", folder, err, out)
		}
		flag := filepath.Base(archive) + ".done"
		// Stop when the flag that marks a finished copy stays unwritten
		if err := os.WriteFile(filepath.Join(filepath.Dir(archive), flag), []byte("finished\n"), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		// Stop when the archive and its flag fail to reach the VM the way Remote - SSH copies them, with one scp
		if out, err := editor.run(t, filepath.Dir(archive), nil, "scp", filepath.Base(archive), flag, "o3s:"+folder); err != nil {
			t.Fatalf("Setup: scp of the server into the VM = %v\n%s", err, out)
		}
		// Stop when the server fails to unpack the way Remote - SSH unpacks it, once it takes the flag
		if out, err := editor.run(t, "", nil, "ssh", "o3s", "cd "+folder+" && rm "+flag+
			" && tar -xf vscode-server.tar.gz --no-same-owner && mv vscode-server*/* ."); err != nil {
			t.Fatalf("Setup: unpack the server in the VM = %v\n%s", err, out)
		}

		// Start the server on a socket, Remote - SSH's mode for remote.SSH.remoteServerListenOnSocket, which reaches
		// across its network namespace, where a port on the namespace's own loopback stays out of the SSH server's reach
		out, err = editor.run(t, "", serveScript(t), "ssh", "o3s", "sh -s -- none "+vscodeCommit+" "+fixture.TokenValue+" o3s/o3s.json")

		// Require the server, in a network namespace that holds the loopback alone, to serve the home to its token
		if err != nil || !strings.Contains(out, `"hosts"`) {
			t.Errorf("VS Code's server in the VM = %v\n%s\nwant the home's settings served to the connection token", err, out)
		}
	})

	t.Run("runs VS Code's server streamed into the cage, which reaches no download host", func(t *testing.T) {
		editor.use(t)
		archive := server.archive(t, dir)
		id, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "docker", "ps", "-q", "--filter", "label=com.docker.compose.service=cage")
		id = strings.TrimSpace(id)
		// Stop when the VM runs no cage
		if err != nil || id == "" {
			t.Fatalf("Setup: find the cage = %v, %q", err, id)
		}
		out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "docker", "exec", id, "curl", "-sS", "--max-time", "20", vscodeHost)
		// Stop when the cage reaches the server's download host, so the server arrives by the copy alone
		if err == nil {
			t.Fatalf("Setup: the cage reached %s\n%s\nwant it turned away", vscodeHost, out)
		}
		archived, err := os.Open(archive)
		// Stop when the archive fails to open
		if err != nil {
			t.Fatalf("Setup: %v", err)
		}
		defer archived.Close()
		folder := ".vscode-server/bin/" + vscodeCommit
		// Stop when the archive fails to reach the cage the way Dev Containers streams it, into tar through docker exec
		if out, err := editor.run(t, "", archived, "ssh", "o3s", "docker exec -i -u "+remoteUser+" "+id+
			" sh -c 'cd && mkdir -p "+folder+" && tar --no-same-owner -xz -C "+folder+" --strip-components=1'"); err != nil {
			t.Fatalf("Setup: stream the server into the cage = %v\n%s", err, out)
		}

		out, err = editor.run(t, "", serveScript(t), "ssh", "o3s", "docker exec -i -u "+remoteUser+" "+id+
			" sh -s -- shared "+vscodeCommit+" "+fixture.TokenValue+" o3s/o3s.json")

		// Require the server to serve the workspace to its token from inside the cage
		if err != nil || !strings.Contains(out, `"hosts"`) {
			t.Errorf("VS Code's server in the cage = %v\n%s\nwant the workspace's settings served to the connection token", err, out)
		}
	})

	// Keep the logs of the first boot once one of its checks failed, while the VM holds them
	if t.Failed() {
		keepLogs(t, dir, "running")
	}

	restarted := t.Run("stops and starts again", func(t *testing.T) {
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

	reached := t.Run("stays reachable over SSH after a restart", func(t *testing.T) {
		editor.use(t)
		// Require the entry to find the VM wherever its new start placed it
		if out, err := editor.ssh(t); err != nil {
			t.Errorf("ssh o3s after a restart = %v\n%s\nwant the VM reached at the address it holds now", err, out)
		}
	})

	// Keep the logs of the restart once one of its checks failed, before the VM goes
	if !restarted || !reached {
		keepLogs(t, dir, "restart")
	}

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

// o3s init makes the home's VM, whose cage runs an engine of its own and leads the way out of the containers that engine
// runs through the host's proxy.
//
// The case boots a VM of its own, so a run shares it out to a job apart from the home's other cases.
func TestTheHomesVMWithANestedEngine(t *testing.T) {
	dir := aHomesVM(t)

	carried := t.Run("carries the way out to the containers the cage's Docker runs", func(t *testing.T) {
		// Let the registry the probe asks through, the one every home takes its cage and features from
		if out, err := stacktest.O3sIn(t, dir, "firewall", "add", fixture.ImageRegistry, "--port", "443"); err != nil {
			t.Fatalf("Setup: o3s firewall add ghcr.io = %v\n%s", err, out)
		}
		stacktest.ANestedEngineIn(t, dir)
		out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "sh", "-c", `cd "$HOME/o3s" && `+
			`"$HOME/.local/share/o3s/devcontainers/bin/devcontainer" up --workspace-folder . --remove-existing-container --log-format json`)
		// Stop when the stack fails to come up again with its nested engine
		if err != nil {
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
		out, err = stacktest.O3sInReading(t, dir, fixture.TokenValue+"\n", "secret", "add", probeSecret)
		// Stop when the secret stays unstored on this machine
		if err != nil {
			t.Fatalf("Setup: store the probe's secret = %v\n%s", err, out)
		}
		// Stop when the registry keeps its tunnel sealed, or the home's files fail to reach the VM
		for _, args := range [][]string{{"firewall", "add", fixture.ImageRegistry, "--port", "443", "--secret", probeSecret}, {"init"}} {
			// Stop at the first step that fails
			if out, err := stacktest.O3sIn(t, dir, args...); err != nil {
				t.Fatalf("Setup: o3s %s = %v\n%s", strings.Join(args, " "), err, out)
			}
		}
		out, err = inCage(`docker run --rm o3s-probe sh -c "curl -sS -v -o /dev/null https://ghcr.io/v2/ 2>&1 | grep -i 'issuer:'"`)
		// Require a nested container to trust the proxy that opens the traffic of a host with a secret
		if err != nil || !strings.Contains(out, stacktest.ProxyIssuer) {
			t.Errorf("a nested container's TLS to a host with a secret = %v\n%s\nwant it through the proxy, issued by %s", err, out, stacktest.ProxyIssuer)
		}
		own := `curl -sS -v -o /dev/null --cacert /etc/ssl/certs/ca-certificates.crt https://ghcr.io/v2/ 2>&1 | grep -i 'issuer:'`
		// Let a client that keeps its own trust store meet the proxy once
		_, _ = inCage(`docker run --rm o3s-probe sh -c "` + own + `"`)
		out, err = inCage(`docker run --rm o3s-probe sh -c "` + own + `"`)
		// Require a client that keeps its own trust store to reach the host itself on its second try
		if err != nil || strings.Contains(out, stacktest.ProxyIssuer) || !strings.Contains(strings.ToLower(out), "issuer:") {
			t.Errorf("a nested client with its own trust store, on its second try = %v\n%s\nwant the host's own certificate", err, out)
			script, _ := os.ReadFile("testdata/probe/trust.sh")
			trust, err := inCage(`docker run --rm o3s-probe sh -c "echo ` + base64.StdEncoding.EncodeToString(script) +
				` | base64 -d > /tmp/trust.sh && sh /tmp/trust.sh '` + stacktest.ProxyIssuer + `' https://ghcr.io/v2/"`)
			t.Logf("what the nested client trusts (%v):\n%s", err, trust)
		}
	})

	// Keep the logs of the boot once its case failed, while the VM holds them
	if !carried {
		keepLogs(t, dir, "running")
	}
}

// aHomesVM makes a home with o3s init in a VM on this system's own engine, loads the stack's images from this commit
// in it, removes the VM once the test ends, and hands back the home's folder.
func aHomesVM(t *testing.T) string {
	t.Helper()
	dir := stacktest.AVMHost(t)
	stacktest.RemoveVMAtEnd(t, dir)
	out, err := stacktest.O3sIn(t, dir, "init")
	// Stop when the home fails to come up in its VM, with the logs of its start kept
	if err != nil {
		keepLogs(t, dir, "init")
		t.Fatalf("o3s init = %v, want the home made with its VM\n%s", err, out)
	}
	stacktest.ACageIn(t, dir)
	return dir
}

// vmHome is the suite's home as the network cases reach it, its cage inside the VM.
type vmHome struct {
	dir string
}

// Kind names the home the VM holds.
func (vmHome) Kind() stacktest.Homes {
	return stacktest.VMHome
}

// Settings is the allowlist's file in the folder this machine keeps the VM home's files in, which the host process
// reads.
func (vmHome) Settings(t *testing.T) string {
	t.Helper()
	r, err := homes.Load(homes.Default)
	// Stop when the machine keeps no record of the home
	if err != nil {
		t.Fatalf("Setup: read the home's record = %v", err)
	}
	return filepath.Join(r.Path, config.File)
}

// O3s runs o3s in the home's folder, with the input on its stdin.
func (h vmHome) O3s(t *testing.T, in string, args ...string) (string, error) {
	t.Helper()
	return stacktest.O3sInReading(t, h.dir, in, args...)
}

// InCage runs the script in the VM's running cage as the user VS Code connects as.
func (h vmHome) InCage(t *testing.T, script string) (string, error) {
	t.Helper()
	id, err := stacktest.O3sIn(t, h.dir, "cage", "shell", "--vm", "--", "docker", "ps", "-q", "--filter", "label=com.docker.compose.service=cage")
	id = strings.TrimSpace(id)
	// Stop when the VM runs no cage
	if err != nil || id == "" {
		t.Fatalf("Setup: find the cage = %v, %q", err, id)
	}
	return stacktest.O3sIn(t, h.dir, "cage", "shell", "--vm", "--", "docker", "exec", "-u", remoteUser, id,
		"sh", "-c", decoded(script))
}

// InBuild runs the script in a container of the cage's image on the VM's own engine, the one the home's builds run
// on, with no proxy named.
func (h vmHome) InBuild(t *testing.T, script string) (string, error) {
	t.Helper()
	return stacktest.O3sIn(t, h.dir, "cage", "shell", "--vm", "--", "docker", "run", "--rm", stacktest.CageImage, "sh", "-c", decoded(script))
}

// decoded is a command that runs the script carried in base64, so it reaches the shell as written through every shell
// on the way.
func decoded(script string) string {
	return "echo " + base64.StdEncoding.EncodeToString([]byte(script)) + " | base64 -d | sh"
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
	return e.run(t, "", nil, "ssh", "o3s", "true")
}

// run runs one of the system's SSH clients, ssh or scp, through the SSH config o3s wrote for the user, in the folder dir
// with in as its input, where either is set.
func (e editor) run(t *testing.T, dir string, in io.Reader, client string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), client, append([]string{"-F", filepath.Join(e.home, ".ssh", "config"), "-o", "BatchMode=yes"}, args...)...)
	cmd.Dir = dir
	cmd.Stdin = in
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// vscodeServer is a folder on the user's machine that holds VS Code's server once the editor downloads it.
type vscodeServer struct {
	dir string
}

// aVSCodeServer lays out the folder, which outlives every subtest that uses it.
func aVSCodeServer(t *testing.T) vscodeServer {
	t.Helper()
	return vscodeServer{dir: t.TempDir()}
}

// archive downloads the server for the VM's architecture the way the editor's extensions download it, once for every
// subtest, and hands back where it lies.
func (s vscodeServer) archive(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(s.dir, "vscode-server.tar.gz")
	// Take the archive an earlier subtest downloaded
	if _, err := os.Stat(path); err == nil {
		return path
	}
	out, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "uname", "-m")
	arch, known := map[string]string{"x86_64": "x64", "aarch64": "arm64"}[strings.TrimSpace(out)]
	// Stop when the VM's architecture stays unknown
	if err != nil || !known {
		t.Fatalf("Setup: uname -m in the VM = %v, %q, want x86_64 or aarch64", err, out)
	}
	url := fmt.Sprintf(vscodeServerURL, vscodeCommit, arch)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	// Stop when the request fails to form
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	// Stop when the server fails to download
	if err != nil {
		t.Fatalf("Setup: GET %s = %v", url, err)
	}
	defer resp.Body.Close()
	// Stop when the download host turns the request away
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Setup: GET %s = %s, want 200 OK", url, resp.Status)
	}
	partial := path + ".part"
	file, err := os.Create(partial)
	// Stop when the archive fails to open for writing
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	_, err = io.Copy(file, resp.Body)
	// Stop when the archive arrives in part
	if err = errors.Join(err, file.Close()); err != nil {
		t.Fatalf("Setup: download %s = %v", url, err)
	}
	// Stop when the whole archive fails to take its name
	if err := os.Rename(partial, path); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return path
}

// serveScript opens the script that starts VS Code's server the way the editor's extensions start it.
func serveScript(t *testing.T) io.Reader {
	t.Helper()
	script, err := os.ReadFile("testdata/vscode/serve.sh")
	// Stop when the script fails to read
	if err != nil {
		t.Fatalf("Setup: read the server's start script = %v", err)
	}
	return bytes.NewReader(script)
}

// keepLogs collects the home's logs with o3s cage logs into a folder named for the moment within the one the run names,
// o3s's and the VM's engine's logs on this host and o3s's logs with the engine's view of the cage in the VM, whatever
// state the VM stands in, along with the log of the engine inside the cage.
func keepLogs(t *testing.T, dir, moment string) {
	t.Helper()
	logs := os.Getenv(stacktest.FailureLogsSetting)
	// Leave the logs of a run that names no folder to the VM
	if logs == "" {
		return
	}
	logs = filepath.Join(logs, moment)
	// Note logs the command fails to collect in full
	if out, err := stacktest.O3sIn(t, dir, "cage", "logs", logs); err != nil {
		t.Logf("o3s cage logs %s = %v\n%s", logs, err, out)
	}
	engine, err := stacktest.O3sIn(t, dir, "cage", "shell", "--vm", "--", "sh", "-c",
		`docker exec "$(docker ps -q --filter label=com.docker.compose.service=cage | head -n 1)" cat /tmp/dockerd.log`)
	// Note an engine log the cage fails to hand over
	if err != nil {
		t.Logf("read the log of the engine inside the cage = %v", err)
	}
	_ = os.WriteFile(filepath.Join(logs, "engine.log"), []byte(engine), 0o600)
}
