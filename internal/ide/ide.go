// Package ide opens an o3s home's workspace in VS Code straight in its cage.
package ide

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// workspaceFolder is where the cage mounts the home, as the stack's devcontainer.json names it.
const workspaceFolder = "/home/ubuntu/o3s"

// URI is the address a VS Code Remote-SSH window opens a home's workspace at in the Dev Containers extension: the
// home's folder in hex, the SSH host the window reaches it through, and the workspace inside the cage.
func URI(hostPath, sshHost, workspace string) string {
	authority := "dev-container+" + hex.EncodeToString([]byte(hostPath))
	// Open the cage on the machine VS Code reaches over SSH
	if sshHost != "" {
		authority += "@ssh-remote+" + sshHost
	}
	return "vscode-remote://" + authority + path.Join(workspaceFolder, workspace)
}

// SSHURI is the address VS Code opens a home's workspace at over the SSH entry o3s writes for the home's cage: the
// entry's name, and the workspace inside the cage.
func SSHURI(alias, workspace string) string {
	return "vscode-remote://ssh-remote+" + alias + path.Join(workspaceFolder, workspace)
}

// OverSSH reports whether VS Code reaches a home's cage over the cage's own SSH entry from the environment: from this
// machine, and from Windows beside WSL.
func OverSSH(e Env) bool {
	switch e.(type) {
	// Reach the cage over its entry from a VS Code on this machine or beside WSL
	case linux, wsl:
		return true
	}
	return false
}

// SSHClient is the SSH client VS Code reaches a cage with, as o3s writes its entries for it.
type SSHClient struct {
	// Dir is the folder o3s writes the client's entries, keys and pins in.
	Dir string
	// ClientDir is that folder the way the client names it, with forward slashes.
	ClientDir string
	// Config is the user's SSH config the client reads, which includes every entry o3s writes.
	Config string
	// Runner is the words that run a program of this machine from the client, and empty where the client runs here.
	Runner []string
}

// Env is the environment o3s runs in, as VS Code sees it.
type Env interface {
	// Check names what VS Code needs before it opens the cage.
	Check(ctx context.Context) error
	// SSHHost is the name VS Code reaches the machine by over SSH, and empty where VS Code runs on it.
	SSHHost() string
	// SSHClient is the SSH client VS Code reaches a cage with, where it reaches one over the cage's own entry.
	SSHClient(ctx context.Context) (SSHClient, error)
}

// Detect finds the environment o3s runs in: a session over SSH, WSL where it names its distribution, and Linux
// otherwise.
func Detect() Env {
	// Take a session over SSH, which VS Code reaches through the host it connected to
	if os.Getenv("SSH_CONNECTION") != "" {
		return remote{host: os.Getenv("O3S_SSH_HOST"), window: os.Getenv("VSCODE_IPC_HOOK_CLI") != ""}
	}
	return machine()
}

// machine is the environment of this machine itself, however a shell reached it: WSL where it names its distribution,
// and Linux otherwise.
func machine() Env {
	// Take WSL where it names its distribution
	if distro := os.Getenv("WSL_DISTRO_NAME"); distro != "" {
		return wsl{distro: distro}
	}
	return linux{}
}

// MachineSSHClient is the SSH client a VS Code beside this machine reaches a cage with, whose entries o3s keeps
// however a shell reached the machine, so a session over SSH finds the entries a desktop or WSL wrote.
func MachineSSHClient(ctx context.Context) (SSHClient, error) {
	return machine().SSHClient(ctx)
}

// Route is how a VS Code reaches the cage of a home in its VM from the environment o3s runs in.
type Route int

const (
	// NoRoute leaves the VM's cage to a terminal, as no VS Code there reaches the VM.
	NoRoute Route = iota
	// Direct reaches the VM's cage over the SSH entry o3s writes for the cage, from a VS Code on this machine or beside
	// WSL.
	Direct
	// ThroughHost reaches the VM's engine through this machine, from a VS Code Remote-SSH window on it, by attaching
	// to the running cage over a Docker context that reaches the VM over its SSH entry.
	ThroughHost
)

// VMRoute picks the route a VS Code takes to the cage of a home in its VM: over the cage's SSH entry from this machine
// or beside WSL,
// through this machine from a Remote-SSH window that names the host it connected with, and none otherwise.
func VMRoute(e Env) Route {
	switch e := e.(type) {
	// Reach the VM's cage over its own SSH entry from a VS Code on this machine or beside WSL
	case linux, wsl:
		return Direct
	// Reach the VM through this machine from a Remote-SSH window that names its host
	case remote:
		// Leave a terminal outside a named Remote-SSH window to the shell
		if !e.window || e.host == "" {
			return NoRoute
		}
		return ThroughHost
	}
	return NoRoute
}

// VMCheck names why no VS Code reaches the cage of a home in its VM from the environment: what a Remote-SSH session
// lacks, and the shell elsewhere. It passes where a route stands.
func VMCheck(ctx context.Context, e Env) error {
	// Pass where a route stands
	if VMRoute(e) != NoRoute {
		return nil
	}
	// Name what a Remote-SSH session lacks
	if r, ok := e.(remote); ok {
		return r.Check(ctx)
	}
	return errors.New("a home's cage in its VM opens in a VS Code on this machine or in a VS Code Remote-SSH window on it, " +
		"open it in a terminal with o3s cage shell")
}

// Programs names what the route runs on this machine: the VS Code CLI, and Docker's CLI through this machine.
func (r Route) Programs() []string {
	switch r {
	// Run the VS Code CLI alone over the cage's SSH entry
	case Direct:
		return []string{"code"}
	// Run the VS Code CLI and Docker's CLI through this machine
	case ThroughHost:
		return []string{"code", "docker"}
	// Run nothing where no route stands
	case NoRoute:
	}
	return nil
}

// OpensVM reports whether VS Code opens the cage of a home in its VM from the environment, on a route that stands with
// every program it runs on PATH, which decides both what cage ide does and what o3s offers next.
func OpensVM(e Env) bool {
	r := VMRoute(e)
	// Leave the cage to a terminal where no route stands
	if r == NoRoute {
		return false
	}
	// Require every program the route runs
	for _, p := range r.Programs() {
		// Leave the cage to a terminal where a program is missing
		if _, err := exec.LookPath(p); err != nil {
			return false
		}
	}
	return true
}

// linux is a Linux host, where VS Code sees the folder as it is.
type linux struct{}

// Check passes, since VS Code reaches the cage from this machine with what it has.
func (linux) Check(context.Context) error {
	return nil
}

// SSHHost is empty, since VS Code runs on the machine itself.
func (linux) SSHHost() string {
	return ""
}

// SSHClient is the SSH client of this machine, which reads o3s's folder of SSH entries through the user's SSH config.
func (linux) SSHClient(context.Context) (SSHClient, error) {
	home, err := os.UserHomeDir()
	// Hand back a user whose folder stays unknown
	if err != nil {
		return SSHClient{}, err
	}
	return SSHClient{Dir: paths.SSH(), ClientDir: filepath.ToSlash(paths.SSH()), Config: filepath.Join(home, ".ssh", "config")}, nil
}

// remote is a machine reached over SSH, where a VS Code Remote-SSH window opens the cage through the host it
// connected to.
type remote struct {
	// host is the name the window connected with.
	host string
	// window reports whether the terminal belongs to a VS Code window, which its code command reaches.
	window bool
}

// Check passes in a VS Code Remote-SSH terminal that names the host the window connected with, and names what to
// set otherwise.
func (r remote) Check(context.Context) error {
	// Point at the terminal whose code command reaches a VS Code window
	if !r.window {
		return errors.New("o3s cage ide over SSH runs in the terminal of a VS Code Remote-SSH window")
	}
	// Point at the variable that names the host the window connected with
	if r.host == "" {
		return errors.New("o3s cage ide over SSH reads the host VS Code connected with from O3S_SSH_HOST, " +
			"the name after SSH: in its status bar, e.g. export O3S_SSH_HOST=myvm")
	}
	return nil
}

// SSHHost is the name the window connected with.
func (r remote) SSHHost() string {
	return r.host
}

// SSHClient names the window's own route, since a VS Code Remote-SSH window reaches the cage through the host it
// connected to.
func (remote) SSHClient(context.Context) (SSHClient, error) {
	return SSHClient{}, errors.New("a VS Code Remote-SSH window reaches the cage through the host it connected to")
}

// wsl is a WSL distribution, where VS Code runs on the Windows side.
type wsl struct {
	distro string
}

// Check passes, since VS Code beside WSL reaches the cage with what it has.
func (wsl) Check(context.Context) error {
	return nil
}

// SSHHost is empty, since VS Code reaches WSL on the same machine.
func (wsl) SSHHost() string {
	return ""
}

// wslRunner is the program on the Windows side that runs a program of a WSL distribution.
const wslRunner = "C:/Windows/System32/wsl.exe"

// SSHClient is the SSH client on the Windows side: o3s's folder of SSH entries in the Windows user's local app data,
// which the Windows user's SSH config includes, and wsl.exe, which runs this o3s in the distribution for the client.
func (w wsl) SSHClient(ctx context.Context) (SSHClient, error) {
	appData, err := windowsFolder(ctx, "LOCALAPPDATA")
	// Hand back a Windows folder that stays unknown
	if err != nil {
		return SSHClient{}, err
	}
	profile, err := windowsFolder(ctx, "USERPROFILE")
	// Hand back a Windows folder that stays unknown
	if err != nil {
		return SSHClient{}, err
	}
	dir, err := output(ctx, "wslpath", "-u", appData)
	// Hand back a Windows folder WSL fails to name
	if err != nil {
		return SSHClient{}, err
	}
	home, err := output(ctx, "wslpath", "-u", profile)
	// Hand back a Windows folder WSL fails to name
	if err != nil {
		return SSHClient{}, err
	}
	return SSHClient{
		Dir:       path.Join(dir, "o3s", "ssh"),
		ClientDir: strings.ReplaceAll(appData, `\`, "/") + "/o3s/ssh",
		Config:    path.Join(home, ".ssh", "config"),
		Runner:    []string{wslRunner, "-d", w.distro, "--"},
	}, nil
}

// windowsFolder reads a folder the Windows side names in a variable, in its Windows form.
func windowsFolder(ctx context.Context, variable string) (string, error) {
	dir, err := output(ctx, "cmd.exe", "/c", "echo %"+variable+"%")
	// Hand back a variable Windows leaves unset, which cmd.exe echoes as it is
	if err == nil && (dir == "" || dir == "%"+variable+"%") {
		return "", fmt.Errorf("the Windows side leaves %s unset", variable)
	}
	return dir, err
}

// output runs a command and hands back what it printed, trimmed of line ends.
func output(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return strings.TrimSpace(string(out)), err
}
