// Package sshagent serves the cage its own SSH agent: it relays each signature to the user's agent on the host, so the
// key never enters the cage, once the key's binding and an open window let it through. It follows the OpenSSH agent
// protocol and reads the session binding the cage's SSH client sends (PROTOCOL.agent) to tell where a login goes.
package sshagent

import (
	"bytes"
	"context"
	"errors"
	"net"
	"slices"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// The defaults of a window the cage asks for.
const (
	// Span is how long a window the cage asks for stays open once the user allows it.
	Span = time.Hour
	// Wait is how long a signature waits for the user's answer before it is refused.
	Wait = 2 * time.Minute
)

// ErrRefused reports a request the agent turns away.
var ErrRefused = errors.New("refused by o3s")

// Options are what the agent serves the cage with.
type Options struct {
	// Keys hands back the keys the home binds, as its settings hold them now.
	Keys func() []config.Key
	// Agents are the user's agents the signatures go to.
	Agents *Agents
	// Windows are the windows open on the host.
	Windows *Windows
	// Asker files a window the cage needs in the approval queue and waits for the user's answer.
	Asker approval.Asker
	// Audit records every signature, and the agent records nothing while it is empty.
	Audit *audit.Recorder
	// KnownHosts are the files the destinations' host keys are listed in, OpenSSH's defaults where it is empty.
	KnownHosts []string
	// Span is how long a window the cage asks for stays open, Span where it is zero.
	Span time.Duration
	// Wait is how long a signature waits for the user's answer, Wait where it is zero.
	Wait time.Duration
}

// Server serves the cage's agent connections, one session of bindings for each, and asks for windows under its own
// context, which outlives each connection.
type Server struct {
	ctx    context.Context
	o      Options
	mu     sync.Mutex
	flying map[approval.Window]*flight
}

// flight is one ask for a window that every signature needing that window waits on.
type flight struct {
	done chan struct{}
	ok   bool
}

// New makes the agent with the options, filling the ones left empty. Its asks for windows run until the context ends.
func New(ctx context.Context, o Options) *Server {
	// Read OpenSSH's default host key files where the options name none
	if o.KnownHosts == nil {
		o.KnownHosts = KnownHostsFiles()
	}
	// Open windows for an hour where the options name no span
	if o.Span == 0 {
		o.Span = Span
	}
	// Wait two minutes for an answer where the options name no wait
	if o.Wait == 0 {
		o.Wait = Wait
	}
	// Bind no key where the options name no settings
	if o.Keys == nil {
		o.Keys = func() []config.Key { return nil }
	}
	return &Server{ctx: ctx, o: o, flying: map[approval.Window]*flight{}}
}

// Handle serves one agent connection from the cage until it ends.
func (s *Server) Handle(ctx context.Context, c net.Conn) {
	_ = agent.ServeAgent(&session{s: s, ctx: ctx}, c)
}

// session is one agent connection with the session bindings its SSH client sent.
type session struct {
	s      *Server
	ctx    context.Context
	binds  []bind
	broken bool
}

// bound finds the binding the home holds for a key by its fingerprint alone, among the home's SSH keys.
func (s *Server) bound(fingerprint string) (config.Key, bool) {
	keys := config.KeysOfKind(s.o.Keys(), config.KeySSH)
	i := slices.IndexFunc(keys, func(b config.Key) bool { return b.Fingerprint == fingerprint })
	// Report a key the home binds nowhere
	if i < 0 {
		return config.Key{}, false
	}
	return keys[i], true
}

// List hands the cage the keys of the user's agents the home binds, by their comments.
func (ss *session) List() ([]*agent.Key, error) {
	var out []*agent.Key
	// Keep each key the home binds
	for _, k := range ss.s.o.Agents.Keys(ss.ctx) {
		pub, err := ssh.ParsePublicKey(k.Blob)
		// Keep a key that reads, which the home binds
		if err == nil {
			// Keep a key the home binds
			if _, ok := ss.s.bound(ssh.FingerprintSHA256(pub)); ok {
				out = append(out, k)
			}
		}
	}
	return out, nil
}

// Sign signs with the key's default algorithm.
func (ss *session) Sign(key ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	return ss.SignWithFlags(key, data, 0)
}

// SignWithFlags relays the signature to the user's agent that holds the key, once the key's binding and an open window
// let it through, and records it either way.
func (ss *session) SignWithFlags(key ssh.PublicKey, data []byte, flags agent.SignatureFlags) (*ssh.Signature, error) {
	fp := ssh.FingerprintSHA256(key)
	rec := audit.Signature{Key: fp, Fingerprint: fp}
	sig, err := ss.sign(key, data, flags, &rec)
	rec.Allowed = err == nil
	ss.s.o.Audit.Signature(rec)
	return sig, err
}

// sign decides the signature and relays it, filling the record as it learns what the signature is for.
func (ss *session) sign(key ssh.PublicKey, data []byte, flags agent.SignatureFlags, rec *audit.Signature) (*ssh.Signature, error) {
	up, err := ss.s.o.Agents.find(ss.ctx, key)
	// Refuse a key none of the user's agents holds
	if err != nil {
		rec.Rule = audit.NoAgent
		return nil, err
	}
	defer up.close()
	binding, ok := ss.s.bound(rec.Fingerprint)
	// Refuse a key the home binds nowhere
	if !ok {
		rec.Rule = audit.Unbound
		return nil, ErrRefused
	}
	rec.Key = binding.Name
	win, rule := ss.window(binding, key, data, rec)
	// Refuse a signature outside the key's binding
	if rule != "" {
		rec.Rule = rule
		return nil, ErrRefused
	}
	// Refuse a signature whose window stays closed
	if !ss.s.open(ss.ctx, win) {
		rec.Rule = audit.Closed
		return nil, ErrRefused
	}
	rec.Rule = audit.Window
	sig, err := up.SignWithFlags(key, data, flags)
	// Name a signature the user's agent refused
	if err != nil {
		rec.Rule = audit.NoAgent
	}
	return sig, err
}

// window finds the window a signature needs: a login's toward the destination its session is bound to, or a
// signature's in its namespace. It names the rule that refuses a signature outside the key's binding.
func (ss *session) window(binding config.Key, key ssh.PublicKey, data []byte, rec *audit.Signature) (approval.Window, string) {
	// Take an SSH signature by its namespace
	if ns, err := parseSSHSig(data); err == nil {
		rec.Namespace = ns
		// Refuse a namespace outside the key's binding
		if !slices.Contains(binding.Namespaces, ns) {
			return approval.Window{}, audit.Elsewhere
		}
		return approval.Window{Key: binding.Fingerprint, Namespace: ns}, ""
	}
	l, err := parseLogin(data, key)
	// Refuse data that is neither a login nor an SSH signature
	if err != nil {
		return approval.Window{}, audit.Unknown
	}
	rec.User = l.user
	host, ok := ss.boundTo(l)
	// Refuse a login whose session the client bound to no host, or carries on
	if !ok {
		return approval.Window{}, audit.UnboundSession
	}
	d, ok := destination(binding.Destinations, l.user, func(d string) bool { return matches(ss.s.o.KnownHosts, d, host) })
	// Refuse a login to a host or as a user outside the key's binding
	if !ok {
		return approval.Window{}, audit.Elsewhere
	}
	rec.Destination = d
	return approval.Window{Key: binding.Fingerprint, Destination: d}, ""
}

// destination finds the destination a login as the user to the host goes to: one that names the user first, and a
// bare host, which allows any user, after it.
func destination(destinations []string, user string, host func(string) bool) (string, bool) {
	bare := ""
	// Look at each destination of the binding
	for _, d := range destinations {
		named, _ := config.SplitDestination(d)
		// Pass over a destination of another user or another host
		if named != "" && named != user || !host(d) {
			continue
		}
		// Take a destination that names the user at once
		if named != "" {
			return d, true
		}
		// Keep the first bare host for a login no named user claims
		if bare == "" {
			bare = d
		}
	}
	return bare, bare != ""
}

// boundTo finds the host key a login goes to: the one the client bound the connection to for this session, the way
// OpenSSH's agent reads a binding, and none where the connection carries the agent on.
func (ss *session) boundTo(l login) (ssh.PublicKey, bool) {
	// Find no host on a connection without one binding for a login of its own
	if ss.broken || len(ss.binds) != 1 || ss.binds[0].forwarding {
		return nil, false
	}
	b := ss.binds[0]
	// Find no host for a login of another session
	if !bytes.Equal(l.sessionID, b.sessionID) {
		return nil, false
	}
	// Find no host for a login that names another host key than the binding
	if l.hostKey != nil && !bytes.Equal(l.hostKey.Marshal(), b.hostKey.Marshal()) {
		return nil, false
	}
	return b.hostKey, true
}

// open reports whether the window is open, asking the user once for every signature that waits on it where it is
// closed. Each signature waits until the answer or its own context's end, and the ask runs under the server's context.
func (s *Server) open(ctx context.Context, win approval.Window) bool {
	// Let a signature through on a window open already
	if s.o.Windows.Holds(win) {
		return true
	}
	// Keep a window closed where no one can be asked
	if s.o.Asker == nil {
		return false
	}
	s.mu.Lock()
	f, waiting := s.flying[win]
	// File the ask where no other signature waits on it
	if !waiting {
		f = &flight{done: make(chan struct{})}
		s.flying[win] = f
		go s.ask(win, f)
	}
	s.mu.Unlock()
	// Wait for the answer, or stop waiting once the signature's own context ends
	select {
	case <-f.done:
		return f.ok
	case <-ctx.Done():
		return false
	}
}

// ask asks the user for the window, opens it once the user allows it, and wakes every signature that waits on it.
func (s *Server) ask(win approval.Window, f *flight) {
	e, err := s.o.Asker.Ask(s.ctx, approval.Request{Window: &win, For: s.o.Span}, s.o.Wait)
	// Open the window the user allowed, for the span the user gave it
	if err == nil && e.State == status.Allowed {
		s.o.Windows.Open(win, e.Until())
		f.ok = true
	}
	s.mu.Lock()
	delete(s.flying, win)
	s.mu.Unlock()
	close(f.done)
}

// Extension takes a session binding from the cage's SSH client, the one extension the agent offers.
func (ss *session) Extension(name string, contents []byte) ([]byte, error) {
	// Turn away every other extension as unsupported
	if name != sessionBind {
		return nil, agent.ErrExtensionUnsupported
	}
	b, err := parseBind(contents)
	// Break the session at a binding that fails, as OpenSSH's agent does
	if err != nil {
		ss.broken = true
		return nil, err
	}
	// Check the binding against the ones the connection holds
	for _, have := range ss.binds {
		// Break the session at a second binding after one for a login
		if !have.forwarding {
			ss.broken = true
			return nil, ErrRefused
		}
		same := bytes.Equal(have.sessionID, b.sessionID)
		// Take a repeat of a binding as it stands, and break the session at a session bound to another host
		if same && bytes.Equal(have.hostKey.Marshal(), b.hostKey.Marshal()) {
			return nil, nil
		} else if same {
			ss.broken = true
			return nil, ErrRefused
		}
	}
	// Break the session past the bound of bindings
	if len(ss.binds) >= maxBinds {
		ss.broken = true
		return nil, ErrRefused
	}
	ss.binds = append(ss.binds, b)
	return nil, nil
}

// Signers turns the cage away, as the keys stay with the user's agents.
func (ss *session) Signers() ([]ssh.Signer, error) { return nil, ErrRefused }

// Add turns the cage away, as the agent holds no keys of its own.
func (ss *session) Add(agent.AddedKey) error { return ErrRefused }

// Remove turns the cage away, as the agent holds no keys of its own.
func (ss *session) Remove(ssh.PublicKey) error { return ErrRefused }

// RemoveAll turns the cage away, as the agent holds no keys of its own.
func (ss *session) RemoveAll() error { return ErrRefused }

// Lock turns the cage away, as the user's agents stay the user's to lock.
func (ss *session) Lock([]byte) error { return ErrRefused }

// Unlock turns the cage away, as the user's agents stay the user's to unlock.
func (ss *session) Unlock([]byte) error { return ErrRefused }
