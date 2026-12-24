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
	reported []string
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
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reported = slices.DeleteFunc(a.reported, func(p string) bool { return p == path })
	a.reported = slices.Insert(a.reported, 0, path)
	// Forget the oldest reports past the bound
	if len(a.reported) > maxReported {
		a.reported = a.reported[:maxReported]
	}
	return nil
}

// candidates are the sockets to try, the newest report first and the service manager's last.
func (a *Agents) candidates() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := slices.Clone(a.reported)
	// Try the service manager's agent last, where it names one
	if a.own != "" && !slices.Contains(out, a.own) {
		out = append(out, a.own)
	}
	return out
}

// drop forgets a reported socket that stopped answering.
func (a *Agents) drop(path string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reported = slices.DeleteFunc(a.reported, func(p string) bool { return p == path })
}

// upstream is one of the user's agents, open for one request.
type upstream struct {
	agent.ExtendedAgent
	conn net.Conn
	keys []*agent.Key
}

// open dials the agent at the path and lists its keys, forgetting a reported socket that fails to answer.
func (a *Agents) open(ctx context.Context, path string) (*upstream, error) {
	d := net.Dialer{Timeout: dialTimeout}
	c, err := d.DialContext(ctx, "unix", path)
	// Forget a socket that is gone
	if err != nil {
		a.drop(path)
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(dialTimeout))
	ag := agent.NewClient(c)
	keys, err := ag.List()
	// Forget an agent that fails to list its keys
	if err != nil {
		_ = c.Close()
		a.drop(path)
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	return &upstream{ExtendedAgent: ag, conn: c, keys: keys}, nil
}

// close ends the connection to the agent.
func (u *upstream) close() {
	_ = u.conn.Close()
}

// holding finds the key in the agent, with its comment.
func (u *upstream) holding(key ssh.PublicKey) (*agent.Key, bool) {
	blob := key.Marshal()
	i := slices.IndexFunc(u.keys, func(k *agent.Key) bool { return bytes.Equal(k.Blob, blob) })
	// Report a key the agent lacks
	if i < 0 {
		return nil, false
	}
	return u.keys[i], true
}

// find opens the newest of the user's agents that holds the key, and hands back the key as it lists it.
func (a *Agents) find(ctx context.Context, key ssh.PublicKey) (*upstream, *agent.Key, error) {
	// Try each agent, the newest first
	for _, path := range a.candidates() {
		u, err := a.open(ctx, path)
		// Pass over an agent that fails to answer
		if err != nil {
			continue
		}
		// Take the first agent that holds the key
		if k, ok := u.holding(key); ok {
			return u, k, nil
		}
		u.close()
	}
	return nil, nil, ErrNoAgent
}

// Keys lists every key the user's agents hold, each once, in the order the newest agent lists them.
func (a *Agents) Keys(ctx context.Context) []*agent.Key {
	var out []*agent.Key
	// Ask each agent in turn, the newest first
	for _, path := range a.candidates() {
		u, err := a.open(ctx, path)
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

// Names are the comments and fingerprints of every key the user's agents hold, the names a binding takes a key by.
func (a *Agents) Names(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	// Name each key by its comment and its fingerprint
	for _, k := range a.Keys(ctx) {
		out[k.Comment] = true
		// Name a key that reads by its fingerprint too
		if pub, err := ssh.ParsePublicKey(k.Blob); err == nil {
			out[ssh.FingerprintSHA256(pub)] = true
		}
	}
	return out
}
