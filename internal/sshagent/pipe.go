package sshagent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh/agent"
)

// ErrNotAPipe reports a Windows agent whose pipe or relay o3s starts none of: an agent pipe on the local machine, and
// the Windows PowerShell of the shell that reports it.
var ErrNotAPipe = errors.New("not an agent pipe that Windows PowerShell relays")

// WindowsPipe is the pipe Windows' own OpenSSH agent answers on.
const WindowsPipe = `\\.\pipe\openssh-ssh-agent`

// Relay is the program on the Windows side of WSL that relays an agent pipe, the one Windows ships with.
const Relay = "powershell.exe"

// relayTimeout bounds a relay's first answer, which waits for Windows PowerShell to start, often a second or more.
const relayTimeout = 10 * time.Second

// pipeName matches an agent pipe on the local machine by a name the relay takes as it is.
var pipeName = regexp.MustCompile(`^\\\\\.\\pipe\\([A-Za-z0-9._-]+)$`)

// pipe is an agent pipe on the Windows side of WSL and the Windows PowerShell that relays it, through WSL's interop.
type pipe struct {
	name  string
	relay string
}

// newPipe takes the pipe and its relay where the pipe is an agent pipe on the local machine and the relay is Windows
// PowerShell by its full path.
func newPipe(name, relay string) (pipe, error) {
	m := pipeName.FindStringSubmatch(name)
	// Turn away a name that is no pipe on the local machine
	if m == nil {
		return pipe{}, fmt.Errorf("%s: %w", name, ErrNotAPipe)
	}
	info, err := os.Stat(relay)
	named := filepath.IsAbs(relay) && strings.EqualFold(filepath.Base(relay), Relay)
	// Turn away a relay that is no Windows PowerShell by its full path
	if !named || err != nil || !info.Mode().IsRegular() {
		return pipe{}, fmt.Errorf("%s: %w", relay, ErrNotAPipe)
	}
	return pipe{name: m[1], relay: relay}, nil
}

// relayScript connects to the pipe and copies between it and the relay's own input and output until either side ends,
// and the relay's exit ends the connection.
const relayScript = `$p = [System.IO.Pipes.NamedPipeClientStream]::new('.', '%s', ` +
	`[System.IO.Pipes.PipeDirection]::InOut); $p.Connect(%d); ` +
	`$i = [Console]::OpenStandardInput(); $o = [Console]::OpenStandardOutput(); ` +
	`[void][System.Threading.Tasks.Task]::WaitAny(@($i.CopyToAsync($p), $p.CopyToAsync($o)))`

// dial starts the relay and hands back the connection its input and output carry.
func (p pipe) dial() (net.Conn, error) {
	script := fmt.Sprintf(relayScript, p.name, dialTimeout.Milliseconds())
	cmd := exec.Command(p.relay, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	in, err := cmd.StdinPipe()
	// Hand back a relay whose input stays unopened
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	// Hand back a relay whose output stays unopened
	if err != nil {
		return nil, err
	}
	// Hand back a relay that fails to start
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	here, there := net.Pipe()
	// Carry what the connection writes to the relay
	go func() {
		_, _ = io.Copy(in, there)
		_ = in.Close()
	}()
	// Carry what the relay answers to the connection, and end the connection once the relay exits
	go func() {
		_, _ = io.Copy(there, out)
		_ = there.Close()
		_ = cmd.Wait()
	}()
	return &relayed{Conn: here, cmd: cmd}, nil
}

// relayed is a connection to an agent pipe that its relay carries, and closing it stops the relay.
type relayed struct {
	net.Conn
	cmd  *exec.Cmd
	once sync.Once
}

// Close ends the connection and stops the relay.
func (r *relayed) Close() error {
	r.once.Do(func() { _ = r.cmd.Process.Kill() })
	return r.Conn.Close()
}

// ListPipe lists the keys of the agent on the pipe through the relay, the way a shell in WSL reads Windows' agent.
func ListPipe(ctx context.Context, name, relay string) ([]*agent.Key, error) {
	p, err := newPipe(name, relay)
	// Hand back a pipe or a relay o3s starts none of
	if err != nil {
		return nil, err
	}
	c, err := p.dial()
	// Hand back a relay that fails to start
	if err != nil {
		return nil, err
	}
	defer c.Close()
	deadline := time.Now().Add(relayTimeout)
	// End the list by the context's deadline where it comes first
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.SetDeadline(deadline)
	return agent.NewClient(c).List()
}
