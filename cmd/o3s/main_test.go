package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/homeview"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/registry/registrytest"
)

// update rewrites the expected files inside the scripts to what the binary now writes.
var update = flag.Bool("update", false, "rewrite the expected files inside the scripts")

// fakeDocker stands in for the container engine, so a script sees which containers and stacks run, how the cage last
// ended, the stack the cage was made from as $WORK/cage-digest holds it, which security options the daemon holds, which
// runtimes it offers and which limits it enforces.
const fakeDocker = `#!/bin/sh
echo "$*" >> "$WORK/docker.log"
# Answer each question about the stack and the daemon's security options, the way a host's engine would
case "$*" in
  ps*service=cage*status=exited*) [ -f "$WORK/cage-oom" ] && echo cage-id ;;
  ps*service=cage*) { [ -f "$WORK/cage-up" ] || [ -f "$WORK/cage-listed" ]; } && echo cage-id ;;
  inspect*io.o3s.stack.digest*) echo "$([ -f "$WORK/cage-up" ] && echo true || echo false) $(cat "$WORK/cage-digest" 2>/dev/null)" ;;
  inspect*State}}*) [ -f "$WORK/cage-oom" ] && echo '{"Status":"exited","OOMKilled":true,"ExitCode":137}' || echo '{"Status":"exited","OOMKilled":false,"ExitCode":0}' ;;
  inspect*) [ -f "$WORK/cage-up" ] && echo true || echo false ;;
  compose\ ls*) cat "$WORK/stacks" 2>/dev/null || echo '[]' ;;
  compose\ version*) cat "$WORK/compose-version" 2>/dev/null || echo 5.8.1 ;;
  version*) cat "$WORK/engine-version" 2>/dev/null || echo 29.9.3 ;;
  info*Runtimes*) [ -f "$WORK/sysbox" ] && echo '{"runc":{"path":"runc"},"sysbox-runc":{"path":"/usr/bin/sysbox-runc"}}' || echo '{"runc":{"path":"runc"}}' ;;
  info*MemoryLimit*) [ -f "$WORK/no-limits" ] && echo '{"cpus":false,"memory":false,"pids":false}' || echo '{"cpus":true,"memory":true,"pids":true}' ;;
  info*) [ -f "$WORK/no-apparmor" ] && echo '["name=seccomp,profile=builtin","name=cgroupns"]' || echo '["name=apparmor","name=seccomp,profile=builtin","name=cgroupns"]' ;;
esac
exit 0
`

// fakeDevcontainer stands in for the devcontainer CLI, so a script sees each rebuild an update asks for and each command run in the cage.
// Its up with a JSON log fails where $WORK/up-fails holds what the command it ran printed, which it writes as a record
// of that log.
const fakeDevcontainer = `#!/bin/sh
echo "$*" >> "$WORK/devcontainer.log"
# Answer each command in the cage the way the cage would, as the files a script leaves in $WORK say
case "$*" in
  up*--log-format\ json*) [ -f "$WORK/up-fails" ] && { printf '{"type":"raw","level":3,"timestamp":0,"text":"%s"}\n' "$(cat "$WORK/up-fails")" >&2; echo '{"outcome":"error"}'; exit 1; }
    echo '{"outcome":"success","containerId":"cage-id","composeProjectName":"o3s"}' ;;
  exec*"ssh-add -l") [ -f "$WORK/no-agent" ] && exit 2 ;;
  exec*"ls -A "*) [ -f "$WORK/not-empty" ] && echo README.md ;;
  exec*"git clone "*) [ -f "$WORK/clone-fails" ] && { echo "fatal: repository not found" >&2; exit 128; } ;;
esac
exit 0
`

// fakeSystemctl stands in for the user's systemd manager, so a script sees each command o3s gives it.
const fakeSystemctl = `#!/bin/sh
echo "$*" >> "$WORK/systemctl.log"
`

// fakeLimactl stands in for Lima, keeping its VMs in a file, so a script sees each VM o3s boots, runs commands in and
// deletes. It writes its log records as JSON on stderr and a download's progress as plain lines, and it fails
// with a fatal record where $WORK/lima-fails holds the message.
const fakeLimactl = `#!/bin/sh
echo "LIMA_HOME=$LIMA_HOME $*" >> "$WORK/limactl.log"
# Read past the global flags to the command
while [ "${1#--}" != "$1" ]; do shift; done
# Fail with the record a test asks for
if [ -f "$WORK/lima-fails" ] && [ "$1" = start ]; then
  printf '{"level":"fatal","msg":"%s"}\n' "$(cat "$WORK/lima-fails")" >&2
  exit 1
fi
# Answer each command the way Lima does, with the VMs listed in $WORK/vms
case "$1" in
  list) case "$2" in --format=*SSHAddress*) echo 127.0.0.1:1 ;; --format=*) grep -qx "$3" "$WORK/vms" || exit 1; grep -qx "$3" "$WORK/stopped" 2>/dev/null && echo Stopped || echo Running ;; *) cat "$WORK/vms" 2>/dev/null || true ;; esac ;;
  stop) echo "$2" >> "$WORK/stopped" ;;
  start) rm -f "$WORK/stopped"; echo '{"level":"info","msg":"Starting the instance"}' >&2
    echo '819.29 MiB / 819.29 MiB [--] 100.00%' >&2
    for a in "$@"; do case "$a" in --name=*) echo "${a#--name=}" >> "$WORK/vms" ;; -) cat > "$WORK/template.yaml" ;; esac; done ;;
  delete) grep -v "$3" "$WORK/vms" > "$WORK/vms.left"; mv "$WORK/vms.left" "$WORK/vms" ;;
  shell) grep -qx "$2" "$WORK/vms" 2>/dev/null || { echo '{"level":"fatal","msg":"instance does not exist"}' >&2; exit 1; }; shift 2; echo "$*" >> "$WORK/vm.log"
    # Hand over the logs $WORK/guest-logs holds as the VM's o3s collects them, leave the installer and the VM's own o3s
    # to the log, and run any other command here
    case "$*" in "o3s cage logs -") [ -d "$WORK/guest-logs" ] && tar -c -C "$WORK/guest-logs" . ;; *install.sh*|"o3s "*) ;; *) "$@" ;; esac ;;
esac
`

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

// fakeQEMU stands in for QEMU's tools, which a Linux host runs the VM with.
const fakeQEMU = "#!/bin/sh\n"

// fakeCode stands in for the VS Code CLI, so a script sees what it opens.
const fakeCode = `#!/bin/sh
echo "$*" >> "$WORK/code.log"
`

// fakeWslpath stands in for WSL's path converter, naming a folder's Windows form and the Windows side's APPDATA.
const fakeWslpath = `#!/bin/sh
echo "$*" >> "$WORK/wslpath.log"
# Convert the way WSL does, into the Windows form or back into the Linux one
case "$1" in
  -w) echo "\\\\wsl.localhost\\Ubuntu$2" ;;
  -u) echo "$WORK/appdata" ;;
esac
`

// fakeCmd stands in for the Windows shell, naming the APPDATA folder.
const fakeCmd = `#!/bin/sh
echo 'C:\Users\ubuntu\AppData\Roaming'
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
    "hosts": [{"name": "example.com", "ports": [443], "secret": "EXAMPLE_TOKEN", "description": "API"}],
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
	cmds["home"] = homeCmd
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

// homeCmd keeps a home under a name on the script's machine, with its folder, in its VM without one, or with the engine
// that runs its VM and its files in the folder o3s keeps for it: home [--engine ENGINE] NAME [DIR].
func homeCmd(ts *testscript.TestScript, neg bool, args []string) {
	var r homes.Record
	// Take the engine that runs the home's VM, its files in the home's state folder
	if len(args) > 2 && args[0] == "--engine" {
		r.Engine, args = args[1], args[2:]
		r.Path = filepath.Join(homeState(ts.Getenv("WORK"), args[0]), paths.FilesFolder)
	}
	// Turn away a negation or a call without its name
	if neg || len(args) < 1 || len(args) > 2 {
		ts.Fatalf("usage: home [--engine ENGINE] NAME [DIR]")
	}
	r.Name = args[0]
	// Take the folder of a home on this machine
	if len(args) == 2 {
		r.Path = ts.MkAbs(args[1])
	}
	ts.Check(recordHome(ts.Getenv("WORK"), r))
}

// TestMain lets the scripts run this binary as o3s.
func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){"o3s": main})
}

// Every scenario in the scripts holds for the o3s binary.
func TestScripts(t *testing.T) {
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
			fakes := map[string]string{"aa-enabled": fakeAaEnabled, "limactl": fakeLimactl, "code": fakeCode, "wslpath": fakeWslpath, "cmd.exe": fakeCmd, "qemu-img": fakeQEMU, "qemu-system-x86_64": fakeQEMU, "qemu-system-aarch64": fakeQEMU, "systemctl": fakeSystemctl}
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
			env.Setenv("PATH", bin+string(os.PathListSeparator)+env.Getenv("PATH"))
			ptySetup(env)
			return nil
		},
		Cmds: scriptCmds(),
	})
}
