package sshagent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// dialTimeout bounds the dial of one of the user's agents, so an agent gone quiet holds no signature up.
const dialTimeout = 2 * time.Second

// maxReported bounds the sockets the agents keep from the reports of the user's shells.
const maxReported = 16

// ErrNotOwned reports a reported socket that is no socket of the user the host process runs as.
var ErrNotOwned = errors.New("not a socket of this user")

// ErrNoAgent reports a key that none of the user's agents holds.
var ErrNoAgent = errors.New("no agent holds the key, run any o3s command from a shell that has the key's agent")

// Agents are the user's own SSH agents on the host the signatures go to: the one the user's service manager names, and
// the ones the user's shells report, the newest report first.
type Agents struct {
	own      string
	mu       sync.Mutex
	reported []source
}

// source is where one of the user's agents answers: a socket on the host, or an agent pipe on the Windows side of WSL
// that a relay reaches.
type source struct {
	socket string
	pipe   pipe
}

// NewAgents makes the user's agents with the socket the service manager names, empty where it names none.
func NewAgents(own string) *Agents {
	return &Agents{own: own}
}

// Report takes a socket a shell of the user names as the newest of the user's agents, where it is a socket the user
// owns.
func (a *Agents) Report(path string) error {
	// Turn away a path that is no socket of the user
	if err := owned(path); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	a.note(source{socket: path})
	return nil
}

// ReportPipe takes an agent pipe on the Windows side of WSL, which a shell of the user names with the PowerShell that
// relays it, as the newest of the user's agents.
func (a *Agents) ReportPipe(name, relay string) error {
	p, err := newPipe(name, relay)
	// Turn away a pipe or a relay o3s starts none of
	if err != nil {
		return err
	}
	a.note(source{pipe: p})
	return nil
}

// note takes the source as the newest of the user's agents, forgetting the oldest past the bound.
func (a *Agents) note(s source) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reported = slices.DeleteFunc(a.reported, func(r source) bool { return r == s })
	a.reported = slices.Insert(a.reported, 0, s)
	// Forget the oldest reports past the bound
	if len(a.reported) > maxReported {
		a.reported = a.reported[:maxReported]
	}
}

// candidates are the agents to try, the newest report first and the service manager's last.
func (a *Agents) candidates() []source {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := slices.Clone(a.reported)
	// Try the service manager's agent last, where it names one
	if own := (source{socket: a.own}); a.own != "" && !slices.Contains(out, own) {
		out = append(out, own)
	}
	return out
}

// drop forgets a reported agent that stopped answering.
func (a *Agents) drop(s source) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reported = slices.DeleteFunc(a.reported, func(r source) bool { return r == s })
}

// upstream is one of the user's agents, open for one request.
type upstream struct {
	agent.ExtendedAgent
	conn net.Conn
	keys []*agent.Key
}

// open reaches the agent and lists its keys, forgetting a reported agent that fails to answer.
func (a *Agents) open(ctx context.Context, s source) (*upstream, error) {
	c, err := s.dial(ctx)
	// Forget an agent out of reach
	if err != nil {
		a.drop(s)
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(s.wait()))
	ag := agent.NewClient(c)
	keys, err := ag.List()
	// Forget an agent that fails to list its keys
	if err != nil {
		_ = c.Close()
		a.drop(s)
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	return &upstream{ExtendedAgent: ag, conn: c, keys: keys}, nil
}

// wait bounds the agent's first answer: the dial of a socket, and for a pipe the start of its relay as well.
func (s source) wait() time.Duration {
	// Give a relay the time Windows PowerShell takes to start
	if s.pipe != (pipe{}) {
		return relayTimeout
	}
	return dialTimeout
}

// dial connects to the agent: a pipe through its relay, and a socket where its peer runs as the user.
func (s source) dial(ctx context.Context) (net.Conn, error) {
	// Reach a Windows agent through its relay
	if s.pipe != (pipe{}) {
		return s.pipe.dial(ctx)
	}
	d := net.Dialer{Timeout: dialTimeout}
	c, err := d.DialContext(ctx, "unix", s.socket)
	// Hand back a socket that is gone
	if err != nil {
		return nil, err
	}
	// Turn away a socket that another user serves
	if err := peerOwned(c); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

// close ends the connection to the agent.
func (u *upstream) close() {
	_ = u.conn.Close()
}

// holding reports whether the agent holds the key.
func (u *upstream) holding(key ssh.PublicKey) bool {
	blob := key.Marshal()
	return slices.ContainsFunc(u.keys, func(k *agent.Key) bool { return bytes.Equal(k.Blob, blob) })
}

// find opens the newest of the user's agents that holds the key.
func (a *Agents) find(ctx context.Context, key ssh.PublicKey) (*upstream, error) {
	// Try each agent, the newest first
	for _, s := range a.candidates() {
		u, err := a.open(ctx, s)
		// Pass over an agent that fails to answer
		if err != nil {
			continue
		}
		// Take the first agent that holds the key
		if u.holding(key) {
			return u, nil
		}
		u.close()
	}
	return nil, ErrNoAgent
}

// Keys lists every key the user's agents hold, each once, in the order the newest agent lists them.
func (a *Agents) Keys(ctx context.Context) []*agent.Key {
	var out []*agent.Key
	// Ask each agent in turn, the newest first
	for _, s := range a.candidates() {
		u, err := a.open(ctx, s)
		// Pass over an agent that fails to answer
		if err != nil {
			continue
		}
		// Take each key no newer agent listed
		for _, k := range u.keys {
			// Take a key the list lacks
			if !slices.ContainsFunc(out, func(o *agent.Key) bool { return bytes.Equal(o.Blob, k.Blob) }) {
				out = append(out, k)
			}
		}
		u.close()
	}
	return out
}

// Fingerprints are the fingerprints of every key the user's agents hold, the one name a binding takes a key by.
func (a *Agents) Fingerprints(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	// Name each key that reads by its fingerprint
	for _, k := range a.Keys(ctx) {
		// Name a key that reads
		if pub, err := ssh.ParsePublicKey(k.Blob); err == nil {
			out[ssh.FingerprintSHA256(pub)] = true
		}
	}
	return out
}
