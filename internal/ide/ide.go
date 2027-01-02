// Package ide opens an o3s home's workspace in VS Code straight in its cage.
package ide

import (
	"context"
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

// SSHURI is the address VS Code opens a home's workspace at over the SSH entry o3s writes for the home's cage: the
// entry's name, and the workspace inside the cage.
func SSHURI(alias, workspace string) string {
	return "vscode-remote://ssh-remote+" + alias + path.Join(workspaceFolder, workspace)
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
	// Instance is o3s's own VS Code instance, which VS Code opens cages in, where o3s opens them.
	Instance(ctx context.Context) (Instance, error)
}

// Detect finds the environment o3s runs in: a session over SSH, WSL where it names its distribution, and Linux
// otherwise.
func Detect() Env {
	// Take a session over SSH, whose VS Code runs on the machine the session comes from
	if os.Getenv("SSH_CONNECTION") != "" {
		return remote{host: os.Getenv("O3S_SSH_HOST")}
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

// Route is how a VS Code reaches the cage of a home from the environment o3s runs in.
type Route int

const (
	// NoRoute leaves the cage to a terminal, as the environment lacks what names the way to it.
	NoRoute Route = iota
	// Direct reaches the cage over the SSH entry o3s writes for the cage, from a VS Code on this machine or beside WSL.
	Direct
	// ThroughHost reaches the cage from the machine a session over SSH comes from, over the one SSH entry o3s prints
	// for that machine, which runs through this host into the cage.
	ThroughHost
)

// RouteOf picks the route a VS Code takes to the cage of a home: over the cage's SSH entry from this machine or beside
// WSL, through this host from a session over SSH that names it, and none otherwise.
func RouteOf(e Env) Route {
	switch e := e.(type) {
	// Reach the cage over its own SSH entry from a VS Code on this machine or beside WSL
	case linux, wsl:
		return Direct
	// Reach the cage through this host from a session over SSH that names it
	case remote:
		// Leave the cage to a terminal where the session names no host
		if e.host == "" {
			return NoRoute
		}
		return ThroughHost
	}
	return NoRoute
}

// Programs names what the route runs on this machine: the VS Code CLI over the cage's own SSH entry, and nothing where
// o3s prints the entry for the machine VS Code runs on.
func (r Route) Programs() []string {
	// Run the VS Code CLI over the cage's SSH entry
	if r == Direct {
		return []string{"code"}
	}
	return nil
}

// Opens reports whether VS Code reaches the cage of a home from the environment, on a route that stands with every
// program it runs on PATH, which decides both what cage ide does and what o3s offers next.
func Opens(e Env) bool {
	r := RouteOf(e)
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

// remote is a machine reached over SSH, whose VS Code runs on the machine the session comes from and reaches the cage
// through this host.
type remote struct {
	// host is the name the machine the session comes from reaches this host by.
	host string
}

// Check passes in a session over SSH that names the host the machine it comes from reaches this one by, and names
// what to set otherwise.
func (r remote) Check(context.Context) error {
	// Point at the variable that names this host for the machine the session comes from
	if r.host == "" {
		return errors.New("o3s cage ide over SSH reads the name the machine VS Code runs on reaches this host by " +
			"from O3S_SSH_HOST, e.g. export O3S_SSH_HOST=myvm")
	}
	return nil
}

// SSHHost is the name the machine the session comes from reaches this host by.
func (r remote) SSHHost() string {
	return r.host
}

// SSHClient names the entry o3s prints instead, since the SSH client VS Code runs sits on the machine the session
// comes from, which o3s writes nothing on.
func (remote) SSHClient(context.Context) (SSHClient, error) {
	return SSHClient{}, errors.New("VS Code over SSH reaches the cage over the entry o3s cage ide prints for the machine it runs on")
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
