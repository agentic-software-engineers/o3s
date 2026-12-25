package service

import (
	"log/slog"
	"os"
	"sync"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// Live hands every lookup the snapshot of the home's files as they are at that moment: it looks at the files on each
// lookup and reads them again once one of them changed, so a rule written right before a lookup holds for it.
type Live struct {
	files Files
	log   *slog.Logger
	mu    sync.Mutex
	cur   *Snapshot
	seen  [2]os.FileInfo
	// loaded hears each snapshot the view takes, where one follows the view.
	loaded func(*Snapshot)
	// telling marks a goroutine that tells loaded of the snapshots, and pending a snapshot it has yet to tell.
	telling, pending bool
}

// NewLive reads the home's files once and hands back the live view of them.
func NewLive(f Files, log *slog.Logger) *Live {
	l := &Live{files: f, log: log}
	l.seen = l.look()
	l.cur = Load(f, log)
	return l
}

// latest hands back the snapshot of the files as they are now, taking a fresh one once a file changed and telling the
// one that follows the view of it.
func (l *Live) latest() *Snapshot {
	l.mu.Lock()
	now := l.look()
	// Hand back the snapshot it holds while no file changed
	if !changed(l.seen, now) {
		cur := l.cur
		l.mu.Unlock()
		return cur
	}
	l.seen = now
	l.cur = Load(l.files, l.log)
	cur := l.cur
	l.mu.Unlock()
	l.tell()
	return cur
}

// follow hands each snapshot the view takes to loaded, starting with the one it holds now.
func (l *Live) follow(loaded func(*Snapshot)) {
	l.mu.Lock()
	l.loaded = loaded
	l.mu.Unlock()
	l.tell()
}

// tell hands loaded the newest snapshot. One goroutine tells at a time, outside the view's lock, so loaded may look at
// the view itself, and it tells again of a snapshot taken meanwhile, so loaded ends on the newest.
func (l *Live) tell() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pending = true
	// Leave the snapshot to the goroutine that tells already, or keep it while nothing follows the view
	if l.telling || l.loaded == nil {
		return
	}
	l.telling = true
	// Tell of the newest snapshot until none is pending
	for l.pending {
		l.pending = false
		cur := l.cur
		l.mu.Unlock()
		l.loaded(cur)
		l.mu.Lock()
	}
	l.telling = false
}

// look reads what each file is right now, nil for a file that is missing.
func (l *Live) look() [2]os.FileInfo {
	var out [2]os.FileInfo
	// Read each file's details
	for i, path := range []string{l.files.Config, l.files.Secrets} {
		out[i], _ = os.Stat(path)
	}
	return out
}

// changed reports whether any file appeared, went, was replaced, or was written since the last look.
func changed(before, now [2]os.FileInfo) bool {
	// Compare each file with its last look
	for i := range before {
		a, b := before[i], now[i]
		// Report a file that appeared or went
		if (a == nil) != (b == nil) {
			return true
		}
		// Report a file that was replaced or written
		if a != nil && (!os.SameFile(a, b) || a.Size() != b.Size() || !a.ModTime().Equal(b.ModTime())) {
			return true
		}
	}
	return false
}

// OCSF reports whether the latest snapshot asks for every decision as an OCSF event in the audit file.
func (l *Live) OCSF() bool {
	return l.latest().OCSF()
}

// In hands back the live view of one phase, the policy that phase's proxy and DNS follow.
func (l *Live) In(p config.Phase) Phase {
	return Phase{live: l, phase: p}
}

// Phase is the live view of one phase's allowlist and secrets.
type Phase struct {
	live  *Live
	phase config.Phase
}

// Rule hands back the entry of the latest snapshot that lets the host through on the port over the network in the
// phase.
func (v Phase) Rule(network, host string, port int) (string, bool) {
	return v.live.latest().Rule(v.phase, network, host, port)
}

// NameRule hands back the entry of the latest snapshot that holds the name in the phase.
func (v Phase) NameRule(name string) (string, bool) {
	return v.live.latest().NameRule(v.phase, name)
}

// Secrets hands back the secrets the entry the rule names binds in the phase in the latest snapshot.
func (v Phase) Secrets(rule string) []proxy.Secret {
	return v.live.latest().Secrets(v.phase, rule)
}
