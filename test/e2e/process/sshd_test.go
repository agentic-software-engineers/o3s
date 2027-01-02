//go:build e2e

package process_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// hostKey is the public half of the cage's SSH host key, which the host pins.
const hostKey = "/etc/ssh/o3s/host/ssh_host_ed25519_key"

// A cage holds its SSH host key in a folder root alone reads, and a recreated cage shows the same key, so the host's
// pin on it holds.
func TestARecreatedCageShowsTheSameSSHHostKey(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	before, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "cat", hostKey+".pub")
	// Stop when the cage lacks its host key
	if err != nil || !strings.HasPrefix(before, "ssh-ed25519 ") {
		t.Fatalf("Setup: the cage's host key = %q, %v, want an ed25519 key", before, err)
	}
	modes, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "stat", "-c", "%a %U", "/etc/ssh/o3s/host", hostKey)
	// Require the folder and the key root's alone
	if err != nil || strings.Join(strings.Fields(modes), " ") != "700 root 600 root" {
		t.Errorf("the host key's folder and key = %q, %v, want both root's alone", modes, err)
	}
	// Require the cage's user kept from the key
	if out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "ubuntu", "cat", hostKey); err == nil {
		t.Errorf("the cage's user read the host key, want it refused\n%s", out)
	}
	// Stop when the cage stays in place
	if out, err := exec.CommandContext(t.Context(), "docker", "rm", "--force", raised.ContainerID).CombinedOutput(); err != nil {
		t.Fatalf("Setup: remove the cage = %v\n%s", err, out)
	}

	again, err := stacktest.DevcontainerUp(t)

	// Stop when the stack fails to come up again
	if err != nil {
		t.Fatalf("DevcontainerUp() again = %v", err)
	}
	after, err := stacktest.ContainerExecAs(t, again.ContainerID, "root", "cat", hostKey+".pub")
	// Require the key the cage showed before
	if err != nil || after != before {
		t.Errorf("the recreated cage's host key = %q, %v, want %q", after, err, before)
	}
}

// o3s cage ide opens the workspace over the SSH entry it writes for the cage, which reaches the cage's sshd through o3s
// with the host key pinned, and hands every session the variables the cage runs with.
func TestCageIDEOpensTheCageOverItsOwnSSHEntry(t *testing.T) {
	// Stop when the stack fails to come up
	if _, err := stacktest.DevcontainerUp(t); err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	bin := t.TempDir()
	opened := filepath.Join(bin, "opened")
	// Stop when the stand-in for the VS Code CLI stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "code"), []byte("#!/bin/sh\necho \"$@\" > "+opened+"\n"), 0o755); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	out, err := stacktest.O3s(t, "cage", "ide")

	// Stop when o3s fails to open the cage
	if err != nil {
		t.Fatalf("o3s cage ide = %v\n%s", err, out)
	}
	args, _ := os.ReadFile(opened)
	_, rest, ok := strings.Cut(string(args), "vscode-remote://ssh-remote+")
	alias, _, _ := strings.Cut(rest, "/")
	// Stop when VS Code opens another address than the cage's SSH entry
	if !ok || !strings.HasSuffix(alias, ".cage") {
		t.Fatalf("code %s, want the workspace over the cage's SSH entry", args)
	}
	session, err := exec.CommandContext(t.Context(), "ssh", "-F", filepath.Join(paths.SSH(), alias+".config"), "-o", "BatchMode=yes",
		alias, `printf '%s %s' "$HTTPS_PROXY" "$SSH_AUTH_SOCK"`).CombinedOutput()

	// Require a session over the pinned entry with the cage's proxy and its own SSH agent
	if err != nil || string(session) != "http://proxy.o3s.internal:3128 /run/o3s/agent.sock" {
		t.Errorf("ssh %s = %q, %v, want the cage's proxy and SSH agent", alias, session, err)
	}
}

// o3s cage shell opens a shell in the running cage itself, as the user the cage runs as, which runs the commands it
// reads.
func TestCageShellRunsInTheCageAsItsUser(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	want, err := stacktest.ContainerExecAs(t, raised.ContainerID, "ubuntu", "sh", "-c", "echo $(hostname) $(id -un)")
	// Stop when the cage names no host and user
	if err != nil {
		t.Fatalf("Setup: the cage's host and user = %v", err)
	}

	out, err := stacktest.O3sReading(t, "echo $(hostname) $(id -un)\nexit\n", "cage", "shell")

	// Require the shell in the cage, as the cage's user
	if err != nil || !strings.Contains(out, strings.TrimSpace(want)) {
		t.Errorf("o3s cage shell = %v\n%s\nwant it in the cage as %q", err, out, strings.TrimSpace(want))
	}
}

// The files in the cage that hold the keys sshd lets in: the host's own login key, and the keys the user adds.
const (
	loginKeys = "/etc/ssh/o3s/authorized_keys"
	addedKeys = "/etc/ssh/o3s/authorized_keys.added"
)

// o3s cage ssh-authorize lets the cage accept a key the user adds, beside the host's own login key, once however often
// it comes and with the carriage return Windows PowerShell ends its line with, and prints the pin a session over the
// cage's proxy checks the host key against. It refuses a private key and a second line, and --remove takes the key
// out again, while the host's own key stays as it was.
func TestSSHAuthorizeAddsAKeyBesideTheHostsOwnAndTakesItOutAgain(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	bin := t.TempDir()
	// Stop when the stand-in for the VS Code CLI stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "code"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	// Stop when o3s fails to pair with the cage
	if out, err := stacktest.O3s(t, "cage", "ide"); err != nil {
		t.Fatalf("Setup: o3s cage ide = %v\n%s", err, out)
	}
	own, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "cat", loginKeys)
	// Stop when the cage lacks the host's own login key
	if err != nil || own == "" {
		t.Fatalf("Setup: the host's login key = %q, %v", own, err)
	}
	keys := t.TempDir()
	user := filepath.Join(keys, "user")
	// Make the user's key and another
	for _, name := range []string{"user", "other"} {
		// Stop when a key stays unmade
		if out, err := exec.CommandContext(t.Context(), "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", name+"@example.com", "-f", filepath.Join(keys, name)).CombinedOutput(); err != nil {
			t.Fatalf("Setup: ssh-keygen = %v\n%s", err, out)
		}
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(keys, name))
		// Stop when a key stays unread
		if err != nil {
			t.Fatalf("Setup: %v", err)
		}
		return string(data)
	}
	home := stacktest.Home(t)

	pin, err := stacktest.O3sInReading(t, home, read("user.pub"), "cage", "ssh-authorize")
	again, errAgain := stacktest.O3sInReading(t, home, read("user.pub"), "cage", "ssh-authorize")

	// Stop when the cage refuses the key
	if err != nil || errAgain != nil || pin != again || !strings.Contains(pin, ".cage ssh-ed25519 ") {
		t.Fatalf("o3s cage ssh-authorize = %q, %v, then %q, %v, want the same pin twice", pin, err, again, errAgain)
	}
	fields := strings.Fields(read("user.pub"))
	added, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "cat", addedKeys)
	// Require the key once, without its comment
	if err != nil || added != fields[0]+" "+fields[1]+"\n" {
		t.Errorf("the keys the user added = %q, %v, want the key once without its comment", added, err)
	}
	other := strings.Fields(read("other.pub"))
	// Require a key Windows PowerShell sends, its line ending in a carriage return, taken without it
	if out, err := stacktest.O3sInReading(t, home, strings.ReplaceAll(read("other.pub"), "\n", "\r\n"), "cage", "ssh-authorize"); err != nil {
		t.Errorf("o3s cage ssh-authorize with a carriage return = %q, %v, want the key taken", out, err)
	}
	// Require the key kept without the carriage return
	if added, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "cat", addedKeys); err != nil || !strings.HasSuffix(added, "\n"+other[0]+" "+other[1]+"\n") {
		t.Errorf("the keys the user added = %q, %v, want the key without its carriage return", added, err)
	}
	// Stop when the key with the carriage return stays in
	if out, err := stacktest.O3sInReading(t, home, read("other.pub"), "cage", "ssh-authorize", "--remove"); err != nil {
		t.Fatalf("Setup: o3s cage ssh-authorize --remove = %q, %v", out, err)
	}
	// Require a private key and a second line refused
	for name, in := range map[string]string{"a private key": read("user"), "two lines": read("user.pub") + read("other.pub")} {
		// Report an input the cage took
		if out, err := stacktest.O3sInReading(t, home, in, "cage", "ssh-authorize"); err == nil {
			t.Errorf("o3s cage ssh-authorize with %s = %q, want it refused", name, out)
		}
	}
	alias := strings.Fields(pin)[0]
	session := func() (string, error) {
		entry, err := os.ReadFile(filepath.Join(paths.SSH(), alias+".config"))
		// Stop when the cage's entry stays unread
		if err != nil {
			t.Fatalf("Setup: %v", err)
		}
		var proxy string
		// Take the proxy the cage's entry runs
		for line := range strings.Lines(string(entry)) {
			// Keep the entry's proxy line
			if strings.HasPrefix(strings.TrimSpace(line), "ProxyCommand ") {
				proxy = strings.TrimSpace(line)
			}
		}
		config, knownHosts := filepath.Join(keys, "config"), filepath.Join(keys, "known_hosts")
		// Stop when the user's config and pin stay unwritten
		if err := errors.Join(
			os.WriteFile(knownHosts, []byte(pin), 0o600),
			os.WriteFile(config, []byte("Host "+alias+"\n  "+proxy+"\n  User ubuntu\n  IdentityFile "+user+"\n  IdentitiesOnly yes\n"+
				"  HostKeyAlias "+alias+"\n  UserKnownHostsFile "+knownHosts+"\n  StrictHostKeyChecking yes\n  ForwardAgent no\n"), 0o600),
		); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		out, err := exec.CommandContext(t.Context(), "ssh", "-F", config, "-o", "BatchMode=yes", alias, "id -un").CombinedOutput()
		return string(out), err
	}
	// Require a session with the user's key over the pinned host key
	if out, err := session(); err != nil || strings.TrimSpace(out) != "ubuntu" {
		t.Errorf("ssh with the user's key = %q, %v, want a session as ubuntu", out, err)
	}

	out, err := stacktest.O3sInReading(t, home, read("user.pub"), "cage", "ssh-authorize", "--remove")

	// Stop when the key stays in
	if err != nil {
		t.Fatalf("o3s cage ssh-authorize --remove = %q, %v", out, err)
	}
	// Require the key gone and the session refused
	if added, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "cat", addedKeys); err != nil || added != "" {
		t.Errorf("the keys the user added = %q, %v, want none", added, err)
	}
	// Require the session with the removed key refused
	if out, err := session(); err == nil {
		t.Errorf("ssh with the removed key = %q, want it refused", out)
	}
	// Require the host's own login key as it was
	if after, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "cat", loginKeys); err != nil || after != own {
		t.Errorf("the host's login key = %q, %v, want %q", after, err, own)
	}
}

// A session over the cage's entry runs its command and ends as it does without the helper that installs the editor's
// extensions, which waits for the editor's server apart from the connection, holding none of its streams.
func TestAnSSHSessionEndsWhileTheExtensionsHelperWaits(t *testing.T) {
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}
	bin := t.TempDir()
	opened := filepath.Join(bin, "opened")
	// Stop when the stand-in for the VS Code CLI stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "code"), []byte("#!/bin/sh\necho \"$@\" > "+opened+"\n"), 0o755); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	// Stop when o3s fails to pair with the cage
	if out, err := stacktest.O3s(t, "cage", "ide"); err != nil {
		t.Fatalf("Setup: o3s cage ide = %v\n%s", err, out)
	}
	// Stop when the cage keeps no extension to wait for a server with
	if out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "sh", "-c",
		"echo example.extension | /usr/local/libexec/o3s/sshd-extensions.sh --keep"); err != nil {
		t.Fatalf("Setup: keep an extension = %v\n%s", err, out)
	}
	args, _ := os.ReadFile(opened)
	_, rest, _ := strings.Cut(string(args), "vscode-remote://ssh-remote+")
	alias, _, _ := strings.Cut(rest, "/")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	out, err := exec.CommandContext(ctx, "ssh", "-F", filepath.Join(paths.SSH(), alias+".config"), "-o", "BatchMode=yes", alias, "echo ran").CombinedOutput()

	// Require the command run and the session ended well before the helper gives up
	if err != nil || strings.TrimSpace(string(out)) != "ran" {
		t.Errorf("ssh %s echo ran = %q, %v, want it run and the session ended", alias, out, err)
	}
	// Require the helper waiting apart from the ended session
	if out, err := stacktest.ContainerExecAs(t, raised.ContainerID, "root", "pgrep", "-f", "sshd-extensions.sh"); err != nil {
		t.Errorf("pgrep sshd-extensions.sh = %q, %v, want the helper waiting", out, err)
	}
}
