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
	"regexp"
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
// connection over its standard streams, the one that takes the login key and hands back the host key, and the one
// that takes a key the user adds, or takes it out again.
var cageSSHPrograms = map[string]string{
	"ssh-authorize": "/usr/local/libexec/o3s/sshd-authorize.sh",
	"ssh-pair":      "/usr/local/libexec/o3s/sshd-pair.sh",
	"ssh-proxy":     "/usr/local/libexec/o3s/sshd-stdio.sh",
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

// newCageSSHAuthorize builds the command that lets the home's cage accept the public key on standard input, which the
// machine VS Code runs on logs in with, and prints the line that pins the cage's host key there, or takes the key out
// again with --remove.
func newCageSSHAuthorize() *cobra.Command {
	var remove bool
	c := &cobra.Command{
		Use:   "ssh-authorize",
		Short: "Let the home's cage accept a public key, and print the line that pins its host key",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Take the key out again where the command asks for it
			if remove {
				return cageSSH(cmd, "ssh-authorize", cmd.InOrStdin(), cmd.OutOrStdout(), "--remove")
			}
			r, err := currentHome()
			// Hand back a home that stays unknown
			if err != nil {
				return err
			}
			// Hand the key to the o3s inside the home's VM, which prints the pin itself
			if r.Driven() {
				return cageSSH(cmd, "ssh-authorize", cmd.InOrStdin(), cmd.OutOrStdout())
			}
			var host bytes.Buffer
			// Hand back a cage that takes no key
			if err := cageSSH(cmd, "ssh-authorize", cmd.InOrStdin(), &host); err != nil {
				return err
			}
			pin, err := hostPin(r, host.String())
			// Hand back a host key the cage handed back in another shape
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), pin)
			return nil
		},
	}
	c.Flags().BoolVar(&remove, "remove", false, "take the key out of the cage again")
	return c
}

// cageSSH runs one of the cage's SSH commands with the given streams and arguments: through the o3s inside the VM for
// a home in its VM, and as root in the running cage over the engine otherwise. It fails with the program's own exit
// code.
func cageSSH(cmd *cobra.Command, verb string, in io.Reader, out io.Writer, args ...string) error {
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
		return exitCode(m.d.Exec(cmd.Context(), m.name, in, out, cmd.ErrOrStderr(), m.guest(append([]string{"cage", verb}, args...)...)...))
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
	run := exec.CommandContext(cmd.Context(), "docker", append([]string{"exec", "-i", "-u", "root", cages[0], cageSSHPrograms[verb]}, args...)...) //nolint:gosec // o3s runs the engine on the cage it found, with a program the cage image ships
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
	pin, err := hostPin(r, host.String())
	// Pin nothing the cage handed back in another shape than one public key
	if err != nil {
		return "", err
	}
	// Hand back a pin that stays unwritten
	if err := atomicfile.Write(filepath.Join(dir, cageKnownHostsFile), []byte(pin+"\n"), 0o600); err != nil {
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

// hostPin is the known_hosts line that pins the host key the home's cage handed back under the cage's SSH name, and
// fails where the cage handed back another shape than one public key.
func hostPin(r homes.Record, hostKey string) (string, error) {
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(strings.TrimSpace(hostKey)))
	// Pin nothing the cage handed back in another shape than one public key
	if err != nil {
		return "", fmt.Errorf("the cage of the home %s handed back no host key: %w", r.Name, err)
	}
	return cageAlias(r) + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), nil
}

// printCageSSH prints, for the machine a session over SSH comes from, the two steps that let its VS Code reach the
// home's running cage through this host, as cageSSHSteps words them. o3s writes nothing on that machine.
func printCageSSH(cmd *cobra.Command, host string, r homes.Record, workspace string) error {
	self, err := selfPath()
	// Hand back an o3s that fails to find itself
	if err != nil {
		return err
	}
	fmt.Fprint(cmd.OutOrStdout(), cageSSHSteps(host, self, r, workspace))
	return nil
}

// cageSSHSteps words the three steps on the machine a session over SSH comes from, in the order they run: the SSH
// entry its config takes, whose proxy runs the given o3s on the host with every % doubled, as ssh reads the line, the
// one run that lets the cage accept that machine's key and pins the cage's host key, and the VS Code CLI runs that put
// Remote-SSH in o3s's own VS Code instance and open the cage in it, in a POSIX shell and in Windows PowerShell. Where a
// word needs quotes, one sentence says they follow a POSIX shell.
func cageSSHSteps(host, self string, r homes.Record, workspace string) string {
	alias, o3s := cageAlias(r), []string{self, "--home", r.Name, "cage"}
	proxy := remoteCommand(append(o3s, "ssh-proxy")...)
	authorize := remoteCommand(append(o3s, "ssh-authorize")...)
	steps := fmt.Sprintf(`VS Code reaches the cage from the machine it runs on, through %[1]s, in three steps on that machine.

1. Add this entry to ~/.ssh/config. It carries the connection through %[1]s into the cage, and keeps the SSH agent on that machine:

Host %[2]s
  ProxyCommand %[3]s
  User %[4]s
  ForwardAgent no
  HostKeyAlias %[2]s
  StrictHostKeyChecking yes

2. Once, let the cage accept that machine's key and pin the cage's host key:

ssh %[5]s %[6]s < ~/.ssh/id_ed25519.pub >> ~/.ssh/known_hosts

On Windows, in PowerShell:

Get-Content ~/.ssh/id_ed25519.pub | ssh %[5]s %[6]s | Add-Content ~/.ssh/known_hosts

The same run with ssh-authorize --remove takes the key out of the cage again.
`, host, alias, strings.ReplaceAll("ssh -a -T -o ClearAllForwardings=yes "+shellWord(host)+" "+proxy, "%", "%%"), cageUser,
		shellWord(host), authorize)
	// Say whose quoting the words follow where a word needs quotes
	if shellWord(host) != host || strings.ContainsRune(proxy, '\'') {
		steps += "\nThe quotes above follow a POSIX shell, and a Windows shell needs those words quoted its own way.\n"
	}
	uri := ide.SSHURI(alias, workspace)
	return steps + fmt.Sprintf(`
3. Open the cage in o3s's own VS Code instance, which holds none of the sign-ins of your usual VS Code. The first line
puts Remote-SSH in it, and the theme and extensions you set up there serve every cage:

%[1]s
%[2]s

On Windows, in PowerShell:

%[3]s
%[4]s

In that instance, Remote-SSH: Connect to Host reaches %[5]s as well.
`, instanceLine(posixInstance, "--install-extension", ide.RemoteSSH), instanceLine(posixInstance, "--file-uri", uri),
		instanceLine(powerShellInstance, "--install-extension", ide.RemoteSSH), instanceLine(powerShellInstance, "--file-uri", uri), alias)
}

// The folders of o3s's VS Code instance on the machine VS Code runs on, as a POSIX shell and PowerShell expand them,
// where o3s keeps it on Linux and on Windows.
const (
	posixInstance      = "$HOME/.local/share/o3s/vscode"
	powerShellInstance = "$env:LOCALAPPDATA/o3s/vscode"
)

// instanceLine is the VS Code CLI run in o3s's instance in the folder given, in double quotes that let the shell expand
// the folder, followed by the words given.
func instanceLine(dir string, words ...string) string {
	args := ide.Instance{Dir: dir}.Args(words...)
	// Quote each of the instance's folders, which the shell expands
	for i, a := range args {
		// Take a word that names a folder of the instance
		if strings.HasPrefix(a, dir) {
			args[i] = `"` + a + `"`
		}
	}
	return "code " + strings.Join(args, " ")
}

// plainWord matches a word a shell keeps as it is.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./=@%+:,-]+$`)

// shellWord is a word as a shell reads it back: as it is where the shell keeps it so, and in single quotes otherwise.
func shellWord(word string) string {
	// Keep a word the shell keeps as it is
	if plainWord.MatchString(word) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// remoteCommand is a command the client's ssh hands this host's shell as one line: its words as they are where the
// shell keeps them so, and the quoted line quoted once more otherwise, so the client's own shell hands it over whole.
func remoteCommand(words ...string) string {
	quoted := make([]string, len(words))
	// Quote every word the shell would split or read otherwise
	for i, w := range words {
		quoted[i] = shellWord(w)
	}
	line := strings.Join(quoted, " ")
	// Quote the line once more where a word needs quotes
	if line != strings.Join(words, " ") {
		return shellWord(line)
	}
	return line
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

// removeCageSSH removes the SSH entry of the home's cage with its login key and pin from the SSH client beside this
// machine, however a shell reached it, and passes where they are gone.
func removeCageSSH(cmd *cobra.Command, r homes.Record) error {
	client, err := ide.MachineSSHClient(cmd.Context())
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
