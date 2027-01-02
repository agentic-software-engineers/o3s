package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/homeview"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/registry/registrytest"
	"github.com/agentic-software-engineers/o3s/internal/sops"
	"github.com/agentic-software-engineers/o3s/internal/sshagent"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// update rewrites the expected files inside the scripts to what the binary now writes.
var update = flag.Bool("update", false, "rewrite the expected files inside the scripts")

// fakeDocker stands in for the container engine, so a script sees which containers and stacks run, how the cage last
// ended, when the cage started and under which runtime as $WORK/cage-started and $WORK/cage-runtime hold them, the
// stack the cage was made from as $WORK/cage-digest holds it, which security options the daemon holds, which runtimes
// it offers and which limits it enforces. Its daemon stays out of reach while $WORK/engine-down stands. It keeps one
// context, whose endpoint $WORK/docker-context holds, as releases up to 0.9.3 made it, and removes it. It keeps the VS
// Code extensions it hands the cage in $WORK/extensions, and takes the cage's login key into $WORK/paired and a key the
// user adds into $WORK/authorized, answering both with the cage's host key, and a key the user takes out again into
// $WORK/unauthorized.
const fakeDocker = `#!/bin/sh
echo "$*" >> "$WORK/docker.log"
# Answer each question about the stack and the daemon's security options, the way a host's engine would
case "$*" in
  context\ inspect*) cat "$WORK/docker-context" 2>/dev/null || exit 1 ;;
  context\ rm*) rm -f "$WORK/docker-context" ;;
  exec*sshd-extensions.sh\ --keep) cat > "$WORK/extensions" ;;
  exec*sshd-authorize.sh\ --remove) cat > "$WORK/unauthorized" ;;
  exec*sshd-authorize.sh) cat > "$WORK/authorized"; echo '` + fixture.PublicKey + `' ;;
  exec*sshd-pair.sh) cat > "$WORK/paired"; echo '` + fixture.PublicKey + `' ;;
  ps*name=^o3s-job-*) [ -f "$WORK/job-running" ] && echo job-id ;;
  ps*service=cage*status=exited*) [ -f "$WORK/cage-oom" ] && echo cage-id ;;
  ps*service=cage*) { [ -f "$WORK/cage-up" ] || [ -f "$WORK/cage-listed" ]; } && echo cage-id ;;
  inspect*io.o3s.stack.digest*) echo "$([ -f "$WORK/cage-up" ] && echo true || echo false) $(cat "$WORK/cage-digest" 2>/dev/null)" ;;
  inspect*StartedAt*) echo "$(cat "$WORK/cage-started" 2>/dev/null || echo 1970-01-01T00:00:00Z) $(cat "$WORK/cage-runtime" 2>/dev/null || echo runc)" ;;
  inspect*State}}*) [ -f "$WORK/cage-oom" ] && echo '{"Status":"exited","OOMKilled":true,"ExitCode":137}' || echo '{"Status":"exited","OOMKilled":false,"ExitCode":0}' ;;
  inspect*) [ -f "$WORK/cage-up" ] && echo true || echo false ;;
  compose\ ls*) cat "$WORK/stacks" 2>/dev/null || echo '[]' ;;
  compose\ version*) cat "$WORK/compose-version" 2>/dev/null || echo 5.8.1 ;;
  version*) [ -f "$WORK/engine-down" ] && { echo "Cannot connect to the Docker daemon" >&2; exit 1; }
    cat "$WORK/engine-version" 2>/dev/null || echo 29.9.3 ;;
  info*Runtimes*) [ -f "$WORK/sysbox" ] && echo '{"runc":{"path":"runc"},"sysbox-runc":{"path":"/usr/bin/sysbox-runc"}}' || echo '{"runc":{"path":"runc"}}' ;;
  info*MemoryLimit*) [ -f "$WORK/no-limits" ] && echo '{"cpus":false,"memory":false,"pids":false}' || echo '{"cpus":true,"memory":true,"pids":true}' ;;
  info*) [ -f "$WORK/no-apparmor" ] && echo '["name=seccomp,profile=builtin","name=cgroupns"]' || echo '["name=apparmor","name=seccomp,profile=builtin","name=cgroupns"]' ;;
esac
exit 0
`

// fakeDevcontainer stands in for the devcontainer CLI, so a script sees each rebuild an update asks for and each command run in the cage.
// Its up with a JSON log fails where $WORK/up-fails holds what the command it ran printed, which it writes as a record
// of that log, and its merged configuration is the one $WORK/merged-configuration holds, or an empty one.
const fakeDevcontainer = `#!/bin/sh
echo "$*" >> "$WORK/devcontainer.log"
# Answer each command in the cage the way the cage would, as the files a script leaves in $WORK say
case "$*" in
  read-configuration*) cat "$WORK/merged-configuration" 2>/dev/null || echo '{"mergedConfiguration":{}}' ;;
  up*--log-format\ json*) [ -f "$WORK/up-fails" ] && { printf '{"type":"raw","level":3,"timestamp":0,"text":"%s"}\n' "$(cat "$WORK/up-fails")" >&2; echo '{"outcome":"error"}'; exit 1; }
    echo '{"outcome":"success","containerId":"cage-id","composeProjectName":"o3s"}' ;;
  exec*"ssh-add -l") [ -f "$WORK/no-agent" ] && exit 2; [ -f "$WORK/no-key" ] && { echo "The agent has no identities."; exit 1; } ;;
  exec*"ls -A "*) [ -f "$WORK/not-empty" ] && echo README.md ;;
  exec*"git clone "*) [ -f "$WORK/clone-fails" ] && { cat "$WORK/clone-fails" >&2; exit 128; } ;;
  exec*" test -e /"*) [ -e "$WORK/cage${*##* }" ] || exit 1 ;;
  exec*" cat /"*) cat "$WORK/cage${*##* }" ;;
  exec*" install -D -m 0644 /dev/stdin /"*) file="$WORK/cage${*##* }"; mkdir -p "${file%/*}"; cat > "$file" ;;
esac
exit 0
`

// fakeSOPS stands in for the pinned SOPS release, so a script sees each run and the key it opens a file with in
// the log the script names. It encrypts a document into base64, so a script sees the file holds no value in plain, and
// opens one again.
const fakeSOPS = `#!/bin/sh
echo "$* ${SOPS_AGE_KEY:+key=$SOPS_AGE_KEY}" >> %q
# Encrypt a document into its base64 form, and open one again
case "$3" in
  encrypt) printf 'ENC[%%s]\n' "$(base64 | tr -d '\n')" ;;
  decrypt) sed -e 's/^ENC\[//' -e 's/\]$//' | base64 -d ;;
esac
`

// placeFakeSOPS puts the SOPS stand-in where Ensure finds the pinned binary downloaded before, in the data folder below
// the script's home, logging to sops.log in the script's folder.
func placeFakeSOPS(work string) error {
	dir := filepath.Join(work, ".local", "share", "o3s", "sops", sops.Version())
	// Hand back a folder that stays uncreated
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	asset := sops.Pins()[sops.PinName(runtime.GOOS, runtime.GOARCH)]
	return os.WriteFile(filepath.Join(dir, asset), fmt.Appendf(nil, fakeSOPS, filepath.Join(work, "sops.log")), 0o700) //nolint:gosec // the scripts run the stand-in
}

// fakeSystemctl stands in for the systemd managers, so a script sees each command o3s gives them and when Sysbox's
// units last started as $WORK/sysbox-started holds it. Where a script lets o3s run the host process, a start runs
// the unit's command with the unit's variables and without the shell's agent, its pid in $WORK/<unit>.pid, a start of
// a unit that runs keeps it as the manager does, and a stop ends it and returns once it has ended.
const fakeSystemctl = `#!/bin/sh
echo "$*" >> "$WORK/systemctl.log"
# Name when Sysbox's units last started, as $WORK/sysbox-started holds it
case "$*" in show*sysbox*) cat "$WORK/sysbox-started" 2>/dev/null; exit 0 ;; esac
[ -f "$WORK/run-units" ] || exit 0
for unit; do :; done
units="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
case "$*" in
  *" start "*)
    [ -f "$units/$unit" ] || exit 5
    # Keep a unit that runs, as the manager's start does
    [ -f "$WORK/$unit.pid" ] && kill -0 "$(cat "$WORK/$unit.pid")" 2> /dev/null && exit 0
    (
      # Leave the shell's agent out, as the manager starts a unit without it
      unset SSH_AUTH_SOCK
      while IFS= read -r line; do
        case "$line" in Environment=*) eval "export ${line#Environment=}" ;; esac
      done < "$units/$unit"
      eval "set -- $(sed -n 's/^ExecStart=//p' "$units/$unit")"
      exec "$@" > /dev/null 2>&1
    ) &
    echo $! > "$WORK/$unit.pid" ;;
  *" stop "*|*"disable --now "*)
    if [ -f "$WORK/$unit.pid" ]; then
      pid="$(cat "$WORK/$unit.pid")"
      kill "$pid" 2> /dev/null
      # Return once the unit has ended, as the manager's stop does
      for _ in $(seq 100); do kill -0 "$pid" 2> /dev/null || break; sleep 0.05; done
    fi
    rm -f "$WORK/$unit.pid" ;;
esac
exit 0
`

// endUnits ends every unit the systemctl fake runs in a script's work folder, so no host process outlives its script.
func endUnits(work string) {
	pids, _ := filepath.Glob(filepath.Join(work, "*.service.pid"))
	// End each unit by the pid the fake recorded
	for _, path := range pids {
		b, err := os.ReadFile(path)
		pid, convErr := strconv.Atoi(strings.TrimSpace(string(b)))
		// Skip a record that fails to read
		if err != nil || convErr != nil {
			continue
		}
		// End the process where it still runs
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	}
}

// homeState is the folder o3s keeps for a home on a script's machine, whose home folder is its work folder.
func homeState(work, name string) string {
	return filepath.Join(work, ".local", "state", "o3s", "homes", name)
}

// recordHome keeps a home in the state folder of a script's machine.
func recordHome(work string, r homes.Record) error {
	state := homeState(work, r.Name)
	// Hand back a state folder that stays uncreated
	if err := os.MkdirAll(state, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	// Hand back a record that fails to encode
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(state, "home.json"), data, 0o600)
}

// fakeCode stands in for the VS Code CLI, so a script sees what it opens.
const fakeCode = `#!/bin/sh
echo "$*" >> "$WORK/code.log"
`

// fakeWslpath stands in for WSL's path converter, naming the Windows side's local app data and the Windows user's
// folder in their Linux form below $WORK/windows.
const fakeWslpath = `#!/bin/sh
echo "$*" >> "$WORK/wslpath.log"
# Convert a Windows folder into its Linux form, the way WSL does
case "$2" in
  *Local) echo "$WORK/windows/Local" ;;
  *) echo "$WORK/windows/home" ;;
esac
`

// fakeCmd stands in for the Windows shell, naming the Windows side's local app data and the Windows user's folder.
const fakeCmd = `#!/bin/sh
# Name the folder the variable the command echoes holds
case "$*" in
  *LOCALAPPDATA*) echo 'C:\Users\ubuntu\AppData\Local' ;;
  *) echo 'C:\Users\ubuntu' ;;
esac
`

// fakeLoginctl stands in for logind, so a script sees each command o3s gives it. It answers the user's lingering as
// $WORK/linger holds it, off where the file is missing, and turns lingering on where $WORK/linger-refused is missing.
const fakeLoginctl = `#!/bin/sh
echo "$*" >> "$WORK/loginctl.log"
# Answer the lingering as the script holds it, and turn it on where the script allows it
case "$*" in
  show-user*) cat "$WORK/linger" 2>/dev/null || echo no ;;
  *enable-linger*) [ -f "$WORK/linger-refused" ] && { echo "Could not enable linger: Access denied" >&2; exit 1; }
    echo yes > "$WORK/linger" ;;
esac
exit 0
`

// fakeEngineCA stands in for the VM image's command that reads the proxy's CA, so a script sees each question o3s
// asks it, finds the CA stale where $WORK/engine-stale exists, and fails to check where $WORK/engine-broken exists.
const fakeEngineCA = `#!/bin/sh
echo "$*" >> "$WORK/engine-ca.log"
# Fail to check where the script says so
if [ "$*" = stale ] && [ -f "$WORK/engine-broken" ]; then exit 2; fi
# Find the CA stale where the script says so
case "$*" in stale) [ -f "$WORK/engine-stale" ] ;; esac
`

// fakeSudo stands in for sudo, so a script sees each command o3s runs as root.
const fakeSudo = `#!/bin/sh
echo "$*" >> "$WORK/sudo.log"
`

// fakeAaEnabled answers as a host whose kernel lacks AppArmor, so every script runs free of sudo.
const fakeAaEnabled = `#!/bin/sh
exit 1
`

// tool is a feature that needs a host with a secret, sets env, and keeps its data in a state dir.
const tool = `{
  "id": "tool",
  "version": "2.0.0",
  "options": {
    "stateDir": {"type": "string", "default": ""},
    "mode": {"type": "string", "enum": ["strict", "loose"], "default": "strict", "description": "How strictly the tool checks"},
    "debug": {"type": "boolean", "default": false, "description": "Log every step"},
    "version": {"type": "string", "proposals": ["latest", "lts"], "default": "latest"}
  },
  "customizations": {"o3s": {
    "run": [{"name": "example.com", "ports": [443], "secrets": [{"name": "EXAMPLE_TOKEN"}], "description": "API"}],
    "oauth": [{"name": "EXAMPLE_SIGNIN", "token": "https://example.com/oauth/token", "description": "Sign-in"}],
    "env": [
      {"name": "EXAMPLE_MODE", "value": "strict", "description": "Mode"},
      {"name": "EXAMPLE_HOME", "value": "${stateDir}", "description": "Data"}
    ]
  }}
}`

// scriptCmds gathers every command the scripts call beyond testscript's own.
func scriptCmds() map[string]func(ts *testscript.TestScript, neg bool, args []string) {
	cmds := map[string]func(ts *testscript.TestScript, neg bool, args []string){}
	maps.Copy(cmds, hostCmds)
	maps.Copy(cmds, ptyCmds)
	maps.Copy(cmds, keyCmds)
	cmds["approvals"] = cmdApprovals
	cmds["refusing"] = cmdRefusing
	cmds["home"] = homeCmd
	cmds["policy"] = cmdPolicy
	cmds["viewof"] = viewOfCmd
	return cmds
}

// viewOfCmd writes the view of a home a host pushes into its VM, with the proxy's certificate, into a file: viewof HOME
// CERT FILE.
func viewOfCmd(ts *testscript.TestScript, neg bool, args []string) {
	// Turn away a negation or a call without its three paths
	if neg || len(args) != 3 {
		ts.Fatalf("usage: viewof HOME CERT FILE")
	}
	f, err := os.Create(ts.MkAbs(args[2]))
	ts.Check(err)
	ts.Check(errors.Join(homeview.Write(f, ts.MkAbs(args[0]), ts.MkAbs(args[1])), f.Close()))
}

// homeCmd keeps a home under a name on the script's machine, with its folder, or with the engine that runs its VM and
// its files in the folder o3s keeps for it: home --engine ENGINE NAME or home NAME DIR.
func homeCmd(ts *testscript.TestScript, neg bool, args []string) {
	var r homes.Record
	// Take the engine that runs the home's VM, its files in the home's state folder
	if len(args) > 2 && args[0] == "--engine" {
		r.Engine, args = args[1], args[2:]
		r.Path = filepath.Join(homeState(ts.Getenv("WORK"), args[0]), paths.FilesFolder)
	}
	want := 2
	// Take the name alone after the engine
	if r.Engine != "" {
		want = 1
	}
	// Turn away a negation, or a call without its name and its folder or engine
	if neg || len(args) != want {
		ts.Fatalf("usage: home --engine ENGINE NAME, or home NAME DIR")
	}
	r.Name = args[0]
	// Take the folder of a home on this machine
	if r.Engine == "" {
		r.Path = ts.MkAbs(args[1])
	}
	ts.Check(recordHome(ts.Getenv("WORK"), r))
}

// TestMain lets the scripts run this binary as o3s, its homes' VMs run by the scripted driver, and as the Windows
// PowerShell that relays Windows' agent.
func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){
		"o3s": func() {
			cli.Drivers[vm.Native{}.Engine()] = scriptVM{}
			main()
		},
		sshagent.Relay: windowsRelay,
	})
}

// Every scenario in the scripts holds for the o3s binary.
func TestEveryScriptHoldsForTheBinary(t *testing.T) {
	reg, err := registrytest.New()
	// Stop when the registry fails to come up
	if err != nil {
		t.Fatalf("Setup: registrytest.New() = %v", err)
	}
	t.Cleanup(reg.Close)
	// go installs after node, as its store tells
	goAfterNode := fmt.Sprintf(`{"id": "go", "version": "1.0.0", "options": {"version": {"type": "string", "default": "latest"}}, "installsAfter": [%q]}`, reg.Host+"/features/node")
	// Stop when the store fails to publish
	if err := reg.PushFeatures("features", `{"id": "node"}`, goAfterNode, tool); err != nil {
		t.Fatalf("Setup: PushFeatures(features) = %v", err)
	}

	testscript.Run(t, testscript.Params{
		Dir:                 "testdata/script",
		RequireExplicitExec: true,
		UpdateScripts:       *update,
		Setup: func(env *testscript.Env) error {
			env.Setenv("HOME", env.WorkDir)
			// Keep the home a script's archive lays out in its work folder as the machine's default home
			if _, err := os.Stat(filepath.Join(env.WorkDir, "o3s.json")); err == nil {
				// Hand back a home that stays unrecorded
				if err := recordHome(env.WorkDir, homes.Record{Name: homes.Default, Path: env.WorkDir}); err != nil {
					return err
				}
			}
			// Leave the host process to the scripts that start it themselves
			env.Setenv("O3S_HOST", "skip")
			env.Setenv("REGISTRY", reg.Host)
			// Name the engine this system runs its homes' VMs on
			env.Setenv("ENGINE", vm.Native{}.Engine())
			// Hand the scripts every value of the fixture set by its name
			for name, value := range fixture.Env() {
				env.Setenv(name, value)
			}
			bin := filepath.Join(env.WorkDir, ".bin")
			// Hand back a fake engine that stays unwritten
			if err := os.MkdirAll(bin, 0o750); err != nil {
				return err
			}
			// Hand back a fake engine that stays unwritten
			if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fakeDocker), 0o755); err != nil { //nolint:gosec // the scripts run the fake engine
				return err
			}
			// Hand back a fake devcontainer CLI that stays unwritten
			if err := os.WriteFile(filepath.Join(bin, "devcontainer"), []byte(fakeDevcontainer), 0o755); err != nil { //nolint:gosec // the scripts run the fake CLI
				return err
			}
			fakes := map[string]string{"aa-enabled": fakeAaEnabled, "cmd.exe": fakeCmd, "code": fakeCode, "loginctl": fakeLoginctl, "o3s-engine-ca": fakeEngineCA, "sudo": fakeSudo, "systemctl": fakeSystemctl, "wslpath": fakeWslpath}
			// Write every other fake the scripts call
			for name, script := range fakes {
				// Hand back a fake that stays unwritten
				if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil { //nolint:gosec // the scripts run the fakes
					return err
				}
			}
			// Name the folder testscript put o3s in, so a script can narrow PATH to the fakes and o3s
			for _, dir := range filepath.SplitList(env.Getenv("PATH")) {
				// Take the folder that holds o3s
				if _, err := os.Stat(filepath.Join(dir, "o3s")); err == nil {
					env.Setenv("O3S_DIR", dir)
					break
				}
			}
			// Hand back a SOPS stand-in that stays unplaced
			if err := placeFakeSOPS(env.WorkDir); err != nil {
				return err
			}
			env.Setenv("PATH", bin+string(os.PathListSeparator)+env.Getenv("PATH"))
			ptySetup(env)
			work := env.WorkDir
			env.Defer(func() { endUnits(work) })
			return nil
		},
		Cmds: scriptCmds(),
	})
}
