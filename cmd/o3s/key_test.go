package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rogpeppe/go-internal/testscript"
	"golang.org/x/crypto/ssh"
)

// keyCmds are the script commands that give the user's shell an SSH agent and this machine the host keys it knows.
var keyCmds = map[string]func(ts *testscript.TestScript, neg bool, args []string){
	"addkey":    cmdAddKey,
	"knownhost": cmdKnownHost,
	"useragent": cmdUserAgent,
}

// cmdUserAgent starts ssh-agent for the script, holding a fresh key under the comment, and points the script's
// SSH_AUTH_SOCK at it: useragent COMMENT.
func cmdUserAgent(ts *testscript.TestScript, _ bool, args []string) {
	// Turn away a call other than a comment
	if len(args) != 1 {
		ts.Fatalf("usage: useragent COMMENT")
	}
	dir, err := os.MkdirTemp("/tmp", "o3s")
	ts.Check(err)
	ts.Defer(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "agent.sock")
	run := exec.CommandContext(context.Background(), "ssh-agent", "-D", "-a", sock)
	ts.Check(run.Start())
	ts.Defer(func() { _ = run.Process.Kill(); _ = run.Wait() })
	// Wait until the agent listens
	for i := 0; ; i++ {
		// Go on once the socket appears
		if _, err := os.Stat(sock); err == nil {
			break
		}
		// Stop once the agent has had time enough to listen
		if i > 200 {
			ts.Fatalf("ssh-agent never listened")
		}
		time.Sleep(10 * time.Millisecond)
	}
	addKey(ts, sock, args[0])
	ts.Setenv("SSH_AUTH_SOCK", sock)
}

// cmdAddKey adds another fresh key under the comment to the agent the script's SSH_AUTH_SOCK names: addkey COMMENT.
func cmdAddKey(ts *testscript.TestScript, _ bool, args []string) {
	// Turn away a call other than a comment
	if len(args) != 1 {
		ts.Fatalf("usage: addkey COMMENT")
	}
	addKey(ts, ts.Getenv("SSH_AUTH_SOCK"), args[0])
}

// addKey makes a fresh key under the comment and adds it to the agent on the socket.
func addKey(ts *testscript.TestScript, sock, comment string) {
	dir, err := os.MkdirTemp("", "o3s-key")
	ts.Check(err)
	ts.Defer(func() { _ = os.RemoveAll(dir) })
	key := filepath.Join(dir, "id_ed25519")
	out, err := exec.CommandContext(context.Background(), "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", comment, "-f", key).CombinedOutput()
	// Stop when the key fails to appear
	if err != nil {
		ts.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	add := exec.CommandContext(context.Background(), "ssh-add", key)
	add.Env = append(os.Environ(), "SSH_AUTH_SOCK="+sock)
	// Stop when the agent turns the key away
	if out, err := add.CombinedOutput(); err != nil {
		ts.Fatalf("ssh-add: %v\n%s", err, out)
	}
}

// cmdKnownHost lists a fresh host key for the name in the user's known_hosts: knownhost NAME.
func cmdKnownHost(ts *testscript.TestScript, _ bool, args []string) {
	// Turn away a call other than a name
	if len(args) != 1 {
		ts.Fatalf("usage: knownhost NAME")
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	ts.Check(err)
	signer, err := ssh.NewSignerFromKey(priv)
	ts.Check(err)
	dir := filepath.Join(ts.Getenv("HOME"), ".ssh")
	ts.Check(os.MkdirAll(dir, 0o700))
	f, err := os.OpenFile(filepath.Join(dir, "known_hosts"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	ts.Check(err)
	defer f.Close()
	_, err = f.WriteString(args[0] + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + "\n")
	ts.Check(err)
}

// windowsAgent names the socket of the agent the Windows side of a script holds, which its Windows PowerShell relays.
const windowsAgent = "O3S_TEST_WINDOWS_AGENT"

// windowsRelay stands in for Windows PowerShell relaying Windows' agent pipe: it copies between its own input and
// output and the agent the script names as the Windows side's, and exits the way the relay does where it reaches none.
func windowsRelay() {
	var d net.Dialer
	c, err := d.DialContext(context.Background(), "unix", os.Getenv(windowsAgent))
	// Exit where the Windows side holds no agent
	if err != nil {
		os.Exit(1)
	}
	done := make(chan struct{}, 2)
	// Carry each direction until one ends
	go func() { _, _ = io.Copy(c, os.Stdin); done <- struct{}{} }()
	go func() { _, _ = io.Copy(os.Stdout, c); done <- struct{}{} }()
	<-done
}
