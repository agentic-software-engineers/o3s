package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/crypto/ssh"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/ide"
	"github.com/agentic-software-engineers/o3s/internal/restart"
	"github.com/agentic-software-engineers/o3s/internal/sshconfig"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// cageSSHPrograms names the program in the cage image behind each of the cage's SSH commands: the one that serves a
// connection over its standard streams, and the one that takes the login key and hands back the host key.
var cageSSHPrograms = map[string]string{
	"ssh-proxy": "/usr/local/libexec/o3s/sshd-stdio.sh",
	"ssh-pair":  "/usr/local/libexec/o3s/sshd-pair.sh",
}

// The files o3s keeps for the SSH entry of a home's cage: the key the cage's user logs in with, and the file that pins
// the cage's host key.
const (
	cageKeyFile        = "key"
	cageKnownHostsFile = "known_hosts"
)

// cageUser is the user the cage's sshd lets in, as the cage image's sshd.conf names it.
const cageUser = "ubuntu"

// newCageSSHProxy builds the command an SSH client runs to reach the home's cage, which hands the connection to the
// cage's sshd over the engine.
func newCageSSHProxy() *cobra.Command {
	return &cobra.Command{
		Use:    "ssh-proxy",
		Short:  "Carry an SSH client's connection to the home's cage",
		Hidden: true,
		Args:   usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cageSSH(cmd, "ssh-proxy", cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
}

// newCageSSHPair builds the command that hands the home's cage the login key on standard input, and prints the cage's
// host key.
func newCageSSHPair() *cobra.Command {
	return &cobra.Command{
		Use:    "ssh-pair",
		Short:  "Hand the home's cage its login key, and print its host key",
		Hidden: true,
		Args:   usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cageSSH(cmd, "ssh-pair", cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
}

// cageSSH runs one of the cage's SSH commands with the given streams: through the o3s inside the VM for a home in its
// VM, and as root in the running cage over the engine otherwise. It fails with the program's own exit code.
func cageSSH(cmd *cobra.Command, verb string, in io.Reader, out io.Writer) error {
	r, err := currentHome()
	// Hand back a home that stays unknown
	if err != nil {
		return err
	}
	// Run the command through the o3s inside the home's running VM
	if r.Driven() {
		m, err := managed(r)
		// Hand back a VM out of reach
		if err != nil {
			return err
		}
		state, err := m.state(cmd.Context())
		// Hand back a VM whose state stays unknown
		if err != nil {
			return err
		}
		// Point a VM that stays down at what starts it
		if state != vmstate.Running {
			return notRunning(m.name, state)
		}
		return exitCode(m.d.Exec(cmd.Context(), m.name, in, out, cmd.ErrOrStderr(), m.guest("cage", verb)...))
	}
	cages, err := restart.Containers(cmd.Context(), r.Path, "cage")
	// Hand back an engine that fails to answer
	if err != nil {
		return err
	}
	// Point a cage that runs nowhere at its start
	if len(cages) == 0 {
		return fmt.Errorf("the cage of the home %s is stopped, start it with o3s cage start", r.Name)
	}
	run := exec.CommandContext(cmd.Context(), "docker", "exec", "-i", "-u", "root", cages[0], cageSSHPrograms[verb]) //nolint:gosec // o3s runs the engine on the cage it found, with a program the cage image ships
	run.Stdin, run.Stdout, run.Stderr = in, out, cmd.ErrOrStderr()
	return exitCode(run.Run())
}

// exitCode turns a program that ran and failed into a failure with its own exit code, and hands back every other
// error as it is.
func exitCode(err error) error {
	// Fail with the exit code of a program that ran and failed
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return errExit{code: exit.ExitCode()}
	}
	return err
}

// cageAlias is the name an SSH client reaches a home's cage by, and the name its host key is pinned under: the home's
// stack name with .cage, which no home's name holds.
func cageAlias(r homes.Record) string {
	return r.Stack() + ".cage"
}

// writeCageSSH pairs with the home's running cage and writes its SSH entry where the SSH client VS Code runs reads it:
// it hands the cage the home's login key, made once, pins the host key the cage hands back, and writes the entry that
// reaches the cage through this o3s, which the user's SSH config includes. It hands back the entry's name.
func writeCageSSH(cmd *cobra.Command, env ide.Env, r homes.Record) (string, error) {
	client, err := env.SSHClient(cmd.Context())
	// Hand back a client that stays unknown
	if err != nil {
		return "", err
	}
	alias := cageAlias(r)
	dir, clientDir := filepath.Join(client.Dir, alias), path.Join(client.ClientDir, alias)
	public, err := loginKey(filepath.Join(dir, cageKeyFile))
	// Hand back a login key that stays unmade
	if err != nil {
		return "", err
	}
	var host bytes.Buffer
	// Hand back a cage that takes no login key
	if err := cageSSH(cmd, "ssh-pair", strings.NewReader(public+"\n"), &host); err != nil {
		return "", fmt.Errorf("pair with the cage of the home %s: %w", r.Name, err)
	}
	hostKey := strings.TrimSpace(host.String())
	// Pin nothing the cage handed back in another shape than one public key
	if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(hostKey)); err != nil {
		return "", fmt.Errorf("the cage of the home %s handed back no host key: %w", r.Name, err)
	}
	// Hand back a pin that stays unwritten
	if err := atomicfile.Write(filepath.Join(dir, cageKnownHostsFile), []byte(alias+" "+hostKey+"\n"), 0o600); err != nil {
		return "", err
	}
	self, err := selfPath()
	// Hand back an o3s that fails to find itself
	if err != nil {
		return "", err
	}
	entry := sshconfig.Host{
		Alias:      alias,
		KeyAlias:   alias,
		User:       cageUser,
		Key:        path.Join(clientDir, cageKeyFile),
		KnownHosts: path.Join(clientDir, cageKnownHostsFile),
		Proxy:      append(slices.Clone(client.Runner), self, "--home", r.Name, "cage", "ssh-proxy"),
	}
	// Hand back an entry that stays unwritten
	if err := sshconfig.WriteHost(filepath.Join(client.Dir, alias+".config"), entry); err != nil {
		return "", err
	}
	return alias, sshconfig.EnsureInclude(client.Config, path.Join(client.ClientDir, "*.config"))
}

// loginKey hands back the public half of the login key kept at path, and makes the key where it is missing, readable by
// its owner alone.
func loginKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	// Derive the public half of the key kept already
	if err == nil {
		signer, err := ssh.ParsePrivateKey(data)
		// Hand back a kept key that fails to read
		if err != nil {
			return "", fmt.Errorf("read the cage's login key %s: %w", path, err)
		}
		return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), nil
	}
	// Hand back a key that stays unread for another cause than its absence
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	private, public, err := sshconfig.NewKey()
	// Hand back a key that fails to appear
	if err != nil {
		return "", err
	}
	// Hand back a folder for the key that fails to appear
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	return public, atomicfile.Write(path, private, 0o600)
}

// removeCageSSH removes the SSH entry of the home's cage with its login key and pin from the SSH client VS Code runs,
// and passes where they are gone or where VS Code reaches the cage through another machine.
func removeCageSSH(cmd *cobra.Command, r homes.Record) error {
	env := ide.Detect()
	// Pass where VS Code reaches the cage through another machine, which holds no entry of it
	if !ide.OverSSH(env) {
		return nil
	}
	client, err := env.SSHClient(cmd.Context())
	// Hand back a client that stays unknown
	if err != nil {
		return err
	}
	alias := cageAlias(r)
	// Hand back an entry that outlives its cage
	if err := sshconfig.RemoveHost(filepath.Join(client.Dir, alias+".config")); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(client.Dir, alias))
}
