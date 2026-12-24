// Package service serves the cage's connections from a home's own files: it keeps a live view of the allowlist and
// the secrets, and runs the proxy and the DNS behind the relay with it.
package service

import (
	"log/slog"
	"path/filepath"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// Files names the home's files the service reads.
type Files struct {
	// Config is the home's allowlist, o3s.json in the home's folder.
	Config string
	// Secrets is the file that holds the real values of the secrets.
	Secrets string
}

// Snapshot is one consistent read of the allowlist and the secrets.
type Snapshot struct {
	hosts []config.Host
	keys  []config.Key
	store secrets.Store
	ocsf  bool
}

// Load reads the allowlist and the secrets. An allowlist that fails to read leaves every host refused, and a secrets
// file that fails to read leaves every secret empty, each with a log line saying why.
func Load(f Files, log *slog.Logger) *Snapshot {
	s := &Snapshot{}
	c, err := config.Load(filepath.Dir(f.Config))
	// Refuse every host while the allowlist fails to read
	if err != nil {
		log.Error("allowlist unreadable, refusing every host", "err", err)
		return s
	}
	s.hosts, s.keys, s.ocsf = c.Hosts, c.Keys, c.OCSF
	store, err := secrets.Load(f.Secrets)
	// Send every secret empty while the secrets fail to read
	if err != nil {
		log.Error("secrets unreadable, sending every secret empty", "err", err)
	}
	s.store = store
	return s
}

// open hands back the allowlist of a phase with the hosts whose end time has come left out.
func (s *Snapshot) open(p config.Phase, now time.Time) *config.Config {
	c := &config.Config{}
	// Keep each host the phase needs that is still open
	for _, h := range s.hosts {
		// Keep a host the phase needs whose end time is still ahead, or that stays open for good
		if h.Needed(p) && !h.Expired(now) {
			c.Hosts = append(c.Hosts, h)
		}
	}
	return c
}

// Rule hands back the entry of the phase's open allowlist that lets the host through on the port over the network.
func (s *Snapshot) Rule(p config.Phase, network, host string, port int) (string, bool) {
	return s.open(p, time.Now()).Rule(p, network, host, port)
}

// NameRule hands back the entry of the phase's open allowlist that holds the name.
func (s *Snapshot) NameRule(p config.Phase, name string) (string, bool) {
	return s.open(p, time.Now()).NameRule(p, name)
}

// Secret hands back the secret of the phase's open entry the rule names, the entry that lets a host through, with the
// sites the entry names, or the header while it leaves them empty.
func (s *Snapshot) Secret(p config.Phase, rule string) (proxy.Secret, bool) {
	h, ok := s.open(p, time.Now()).Find(rule)
	// Carry a host sealed while its entry lacks a secret
	if !ok || h.Secret == "" {
		return proxy.Secret{}, false
	}
	value, _ := s.store.Value(h.Secret)
	sites := h.Inject
	// Swap the secret into the header while the entry leaves its sites empty
	if len(sites) == 0 {
		sites = []string{proxy.Header}
	}
	return proxy.Secret{Name: h.Secret, Value: value, Sites: sites}, true
}

// Keys hands back the keys the home binds.
func (s *Snapshot) Keys() []config.Key {
	return s.keys
}

// OCSF reports whether the home's settings ask for every decision as an OCSF event in the audit file.
func (s *Snapshot) OCSF() bool {
	return s.ocsf
}
