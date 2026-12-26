//go:build linux || darwin

package sshagent_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/sshagent"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// needTools skips a test on a machine that lacks the OpenSSH tools it runs.
func needTools(t *testing.T, tools ...string) {
	t.Helper()
	// Look for each tool
	for _, tool := range tools {
		// Skip where the tool is out of reach
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is out of reach", tool)
		}
	}
}

// userAgent is the user's own SSH agent on the host and one key it holds.
type userAgent struct {
	sock string
	// pubFile holds the public half of the key, which ssh-keygen signs by through an agent.
	pubFile     string
	pub         ssh.PublicKey
	fingerprint string
}

// aUserAgent starts ssh-agent holding a fresh key under the fixture's comment, the way the user's session holds one.
func aUserAgent(t *testing.T) userAgent {
	t.Helper()
	needTools(t, "ssh-agent", "ssh-keygen", "ssh-add")
	dir := sockettest.Dir(t)
	sock := filepath.Join(dir, "agent.sock")
	run := exec.CommandContext(context.WithoutCancel(t.Context()), "ssh-agent", "-D", "-a", sock)
	// Stop when the agent fails to start
	if err := run.Start(); err != nil {
		t.Fatalf("Setup: ssh-agent: %v", err)
	}
	t.Cleanup(func() { _ = run.Process.Kill(); _ = run.Wait() })
	waitForSocket(t, sock)
	return addKey(t, sock, dir)
}

// another adds a second key to the user's agent under the same comment, the way ssh-keygen names every key of a
// machine alike.
func (u userAgent) another(t *testing.T) userAgent {
	t.Helper()
	return addKey(t, u.sock, sockettest.Dir(t))
}

// addKey makes a fresh key under the fixture's comment in the folder and adds it to the agent on the socket, keeping
// the private half in the agent alone.
func addKey(t *testing.T, sock, dir string) userAgent {
	t.Helper()
	key := filepath.Join(dir, "id_ed25519")
	// Stop when the key fails to appear
	if out, err := exec.CommandContext(t.Context(), "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", fixture.Key, "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("Setup: ssh-keygen: %v\n%s", err, out)
	}
	add := exec.CommandContext(t.Context(), "ssh-add", key)
	add.Env = append(os.Environ(), "SSH_AUTH_SOCK="+sock)
	// Stop when the agent turns the key away
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("Setup: ssh-add: %v\n%s", err, out)
	}
	// Keep the private half in the agent alone, so nothing signs past it
	if err := os.Remove(key); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	data, _ := os.ReadFile(key + ".pub")
	pub, _, _, _, err := ssh.ParseAuthorizedKey(data)
	// Stop when the public half fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return userAgent{sock: sock, pubFile: key + ".pub", pub: pub, fingerprint: ssh.FingerprintSHA256(pub)}
}

// waitForSocket waits until a socket appears.
func waitForSocket(t *testing.T, path string) {
	t.Helper()
	// Look for the socket until it appears or the wait runs out
	for range 200 {
		// Return once the socket appears
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("Setup: %s never appeared", path)
}

// asker stands in for the approval queue, answering every request alike and counting them. With a hold it answers
// once the hold closes, or hands back the context's end first.
type asker struct {
	mu    sync.Mutex
	state status.Word
	hold  chan struct{}
	asked []approval.Request
}

// Ask records the request and answers it as the asker was told to.
func (a *asker) Ask(ctx context.Context, r approval.Request, _ time.Duration) (approval.Entry, error) {
	a.mu.Lock()
	a.asked = append(a.asked, r)
	a.mu.Unlock()
	// Wait for the hold to close, where the asker holds its answer
	if a.hold != nil {
		select {
		case <-a.hold:
		case <-ctx.Done():
			return approval.Entry{}, ctx.Err()
		}
	}
	return approval.Entry{Request: r, ID: fixture.ApprovalID, Asked: time.Now(), Answered: time.Now(), State: a.state}, nil
}

// waitAsked waits until the asker took a request.
func (a *asker) waitAsked(t *testing.T) {
	t.Helper()
	// Look for a request until one arrives or the wait runs out
	for range 500 {
		// Return once a request arrived
		if len(a.requests()) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("Setup: no request arrived")
}

// requests are the requests the asker took.
func (a *asker) requests() []approval.Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]approval.Request(nil), a.asked...)
}

// cageAgent is the agent the cage reaches, served on a socket of its own, with what it asks and records.
type cageAgent struct {
	sock    string
	windows *sshagent.Windows
	asker   *asker
	log     *bytes.Buffer
}

// lines are the short lines the agent recorded, one per signature.
func (c cageAgent) lines() []string {
	var out []string
	// Read each record's message
	for line := range strings.Lines(c.log.String()) {
		_, msg, _ := strings.Cut(line, "msg=\"")
		msg, _, _ = strings.Cut(msg, "\"")
		out = append(out, msg)
	}
	return out
}

// aCageAgent serves the cage's agent over the user's agent with the keys bound, the asker answering as given, and the
// host keys the file lists.
func aCageAgent(t *testing.T, user userAgent, keys []config.Key, answer status.Word, knownHosts string) cageAgent {
	t.Helper()
	log := &bytes.Buffer{}
	rec := audit.New(audit.Options{Log: slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			// Keep the message alone, apart from the time and level
			if a.Key != slog.MessageKey {
				return slog.Attr{}
			}
			return a
		},
	}))})
	agents := sshagent.NewAgents(user.sock)
	c := cageAgent{sock: filepath.Join(sockettest.Dir(t), "cage.sock"), windows: sshagent.NewWindows(nil), asker: &asker{state: answer}, log: log}
	s := sshagent.New(t.Context(), sshagent.Options{
		Keys: func() []config.Key { return keys }, Agents: agents, Windows: c.windows, Asker: c.asker, Audit: rec,
		KnownHosts: []string{knownHosts},
	})
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "unix", c.sock)
	// Stop when the socket fails to listen
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		// Serve each connection until the listener closes
		for {
			conn, err := l.Accept()
			// End once the listener closes
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				s.Handle(t.Context(), conn)
			}()
		}
	}()
	return c
}

// aServer makes the cage's agent over the user's agent with the keys bound and the asker, recording nothing.
func aServer(t *testing.T, user userAgent, keys []config.Key, ask *asker) *sshagent.Server {
	t.Helper()
	return sshagent.New(t.Context(), sshagent.Options{
		Keys: func() []config.Key { return keys }, Agents: sshagent.NewAgents(user.sock), Windows: sshagent.NewWindows(nil), Asker: ask,
	})
}

// pipeClient reaches the agent over a connection of its own, served under the context given.
func pipeClient(ctx context.Context, t *testing.T, s *sshagent.Server) agent.ExtendedAgent {
	t.Helper()
	cage, served := net.Pipe()
	t.Cleanup(func() { _ = cage.Close(); _ = served.Close() })
	go s.Handle(ctx, served)
	return agent.NewClient(cage)
}

// sshServer is an SSH server on the loopback that takes the one key the user's agent holds.
type sshServer struct {
	port    string
	hostKey ssh.Signer
}

// anSSHServer serves SSH on the loopback, letting in the key and running every command as a success.
func anSSHServer(t *testing.T, user ssh.PublicKey) sshServer {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	hostKey, _ := ssh.NewSignerFromKey(priv)
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		// Let the user's key in alone
		if !bytes.Equal(k.Marshal(), user.Marshal()) {
			return nil, errors.New("unknown key")
		}
		return &ssh.Permissions{}, nil
	}}
	cfg.AddHostKey(hostKey)
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	// Stop when the port fails to listen
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		// Serve each connection until the listener closes
		for {
			c, err := l.Accept()
			// End once the listener closes
			if err != nil {
				return
			}
			go serveSSH(c, cfg)
		}
	}()
	return sshServer{port: strconv.Itoa(l.Addr().(*net.TCPAddr).Port), hostKey: hostKey}
}

// serveSSH runs every command a session asks for as a success, and ends the session.
func serveSSH(c net.Conn, cfg *ssh.ServerConfig) {
	defer c.Close()
	conn, chans, reqs, err := ssh.NewServerConn(c, cfg)
	// Drop a client that fails to log in
	if err != nil {
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(reqs)
	// Answer each session with a success
	for ch := range chans {
		channel, requests, err := ch.Accept()
		// Pass over a channel that fails to open
		if err != nil {
			continue
		}
		go func() {
			// Answer the session's requests, ending it at its command
			for req := range requests {
				_ = req.Reply(req.Type == "exec", nil)
				// End the session once it runs its command
				if req.Type == "exec" {
					_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
					_ = channel.Close()
				}
			}
		}()
	}
}

// knownHosts writes a host key file that lists the server's key under the name.
func knownHosts(t *testing.T, name string, s sshServer) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "known_hosts")
	line := name + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(s.hostKey.PublicKey()))) + "\n"
	// Stop when the file stays unwritten
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return path
}

// login runs the real ssh client from the cage to the server, as the name the host key file lists and as the user,
// through the cage's agent, and hands back how it went.
func login(t *testing.T, cage cageAgent, s sshServer, name, hosts, user string) error {
	t.Helper()
	needTools(t, "ssh")
	//nolint:gosec // the test runs ssh against its own server
	cmd := exec.CommandContext(t.Context(), "ssh", "-F", "/dev/null", "-p", s.port,
		"-o", "BatchMode=yes", "-o", "IdentityAgent="+cage.sock, "-o", "PasswordAuthentication=no",
		"-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile="+hosts, "-o", "GlobalKnownHostsFile=/dev/null",
		"-o", "HostKeyAlias="+name, "-l", user, "127.0.0.1", "true")
	out, err := cmd.CombinedOutput()
	// Name what the client printed where it failed
	if err != nil {
		return errors.New(string(out))
	}
	return nil
}

// sign runs ssh-keygen -Y sign in the namespace through the cage's agent, as git signs a commit.
func sign(t *testing.T, cage cageAgent, user userAgent, namespace string) error {
	t.Helper()
	msg := filepath.Join(t.TempDir(), "commit")
	_ = os.WriteFile(msg, []byte(fixture.Reply), 0o600)
	cmd := exec.CommandContext(t.Context(), "ssh-keygen", "-Y", "sign", "-n", namespace, "-f", user.pubFile, msg)
	cmd.Env = append(os.Environ(), "SSH_AUTH_SOCK="+cage.sock)
	out, err := cmd.CombinedOutput()
	// Name what ssh-keygen printed where it failed
	if err != nil {
		return errors.New(string(out))
	}
	return nil
}

// cageClient reaches the cage's agent as an SSH client does.
func cageClient(t *testing.T, cage cageAgent) agent.ExtendedAgent {
	t.Helper()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "unix", cage.sock)
	// Stop when the agent stays out of reach
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return agent.NewClient(c)
}
